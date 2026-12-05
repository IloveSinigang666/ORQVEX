// SOAR desktop shell.
//
// The UI process owns no sockets: every service call is one JSON frame written
// to the Go service's named pipe (`\\.\pipe\soar-control`), one frame read
// back, then the handle is closed. Frames are 4-byte little-endian
// length-prefixed JSON, capped at 1 MiB on the read side.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::fs::{File, OpenOptions};
use std::io::{Read, Write};
use std::os::windows::process::CommandExt;
use std::sync::atomic::{AtomicU64, Ordering};
use std::thread;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::Manager;

const PIPE_PATH: &str = r"\\.\pipe\soar-control";
/// Refuse to buffer response frames larger than 1 MiB.
const MAX_FRAME_BYTES: u32 = 1024 * 1024;
/// os error 231: all pipe instances are busy, back off and try again.
const ERROR_PIPE_BUSY: i32 = 231;
const BUSY_RETRIES: u32 = 20;
const BUSY_RETRY_DELAY: Duration = Duration::from_millis(50);

/// Monotonic request id, unique per call within this process.
static NEXT_REQUEST_ID: AtomicU64 = AtomicU64::new(1);

/// Response envelope the service answers with, one JSON object per frame.
/// The Go side tags `body` with omitempty, so it may be absent.
#[derive(Debug, Deserialize, Serialize)]
struct PipeResponse {
    id: u64,
    status: u16,
    #[serde(default)]
    body: String,
}

/// Dial the control pipe. While the server reports ERROR_PIPE_BUSY, retry;
/// any other error fails immediately with a human-readable message.
fn open_pipe() -> Result<File, String> {
    let mut last_error = String::from("pipe was never opened");
    for _ in 0..BUSY_RETRIES {
        match OpenOptions::new().read(true).write(true).open(PIPE_PATH) {
            Ok(file) => return Ok(file),
            Err(err) => {
                let code = err.raw_os_error().unwrap_or(0);
                last_error = err.to_string();
                if code != ERROR_PIPE_BUSY {
                    return Err(format!("cannot open '{PIPE_PATH}': {last_error}"));
                }
                thread::sleep(BUSY_RETRY_DELAY);
            }
        }
    }
    Err(format!(
        "'{PIPE_PATH}' stayed busy after {BUSY_RETRIES} retries: {last_error}"
    ))
}

/// Write one frame: 4-byte little-endian length prefix, then the payload.
fn write_frame(stream: &mut impl Write, payload: &[u8]) -> Result<(), String> {
    let len = u32::try_from(payload.len())
        .map_err(|_| format!("request frame of {} bytes is too large", payload.len()))?;
    stream
        .write_all(&len.to_le_bytes())
        .map_err(|err| format!("failed to write frame length: {err}"))?;
    stream
        .write_all(payload)
        .map_err(|err| format!("failed to write frame payload: {err}"))?;
    stream
        .flush()
        .map_err(|err| format!("failed to flush frame: {err}"))?;
    Ok(())
}

/// Read exactly `total` bytes off the pipe.
fn read_exact_bytes(stream: &mut impl Read, total: usize) -> Result<Vec<u8>, String> {
    let mut buffer = Vec::with_capacity(total);
    let mut chunk = [0u8; 8192];
    let mut remaining = total;
    while remaining > 0 {
        let want = remaining.min(chunk.len());
        let read = stream
            .read(&mut chunk[..want])
            .map_err(|err| format!("failed to read from pipe after {} bytes: {err}", buffer.len()))?;
        if read == 0 {
            return Err(format!(
                "pipe closed early: expected {total} bytes, received {}",
                buffer.len()
            ));
        }
        buffer.extend_from_slice(&chunk[..read]);
        remaining -= read;
    }
    Ok(buffer)
}

/// Read one frame: 4-byte little-endian length prefix, then the payload.
fn read_frame(stream: &mut impl Read) -> Result<Vec<u8>, String> {
    let header = read_exact_bytes(stream, 4)?;
    let len = u32::from_le_bytes([header[0], header[1], header[2], header[3]]);
    if len > MAX_FRAME_BYTES {
        return Err(format!(
            "response frame of {len} bytes exceeds the {MAX_FRAME_BYTES} byte limit"
        ));
    }
    read_exact_bytes(stream, len as usize)
}

/// One request frame in, one response frame out, then the pipe is closed.
fn pipe_exchange(method: &str, path: &str, body: Option<&str>) -> Result<PipeResponse, String> {
    let mut stream = open_pipe()?;

    let request_id = NEXT_REQUEST_ID.fetch_add(1, Ordering::Relaxed);
    let request = match body {
        Some(body) => serde_json::json!({
            "id": request_id,
            "method": method,
            "path": path,
            "body": body,
        }),
        None => serde_json::json!({
            "id": request_id,
            "method": method,
            "path": path,
        }),
    };

    let payload = serde_json::to_vec(&request)
        .map_err(|err| format!("failed to serialize request frame: {err}"))?;
    write_frame(&mut stream, &payload)?;

    let response = read_frame(&mut stream)?;
    serde_json::from_slice(&response).map_err(|err| {
        format!(
            "service sent an unreadable response ({err}): {}",
            String::from_utf8_lossy(&response)
        )
    })
}

/// Forward one HTTP-ish call to the service over the named pipe and return
/// the raw JSON response string.
#[tauri::command]
fn pipe_call(method: String, path: String, body: Option<String>) -> Result<String, String> {
    let response = pipe_exchange(&method, &path, body.as_deref())?;
    serde_json::to_string(&response).map_err(|err| format!("failed to serialize response: {err}"))
}

/// Probe the service. A missing service is a normal state, reported as
/// `{"running":false,"reason":...}` rather than an error.
#[tauri::command]
fn service_status() -> Result<String, String> {
    match pipe_exchange("GET", "/api/v1/service/status", None) {
        Ok(response) => {
            let status: serde_json::Value = match serde_json::from_str(response.body.trim()) {
                Ok(value) => value,
                Err(_) => serde_json::Value::String(response.body),
            };
            let report = serde_json::json!({ "running": true, "status": status });
            serde_json::to_string(&report)
                .map_err(|err| format!("failed to serialize service status: {err}"))
        }
        Err(reason) => Ok(serde_json::json!({ "running": false, "reason": reason }).to_string()),
    }
}

fn main() {
    tauri::Builder::default()
        // Must be the first plugin: a second launch hands its args over and
        // this callback focuses (or un-hides) the existing window instead.
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| {
            if let Some(window) = app.get_webview_window("main") {
                let _ = window.show();
                let _ = window.unminimize();
                let _ = window.set_focus();
            }
        }))
        .invoke_handler(tauri::generate_handler![pipe_call, service_status, start_service, save_text_file])
        .setup(|app| {
            // Auto-start the background service (Docker-Desktop model). The
            // repair screen offers the same action when it dies later.
            std::thread::spawn(|| {
                let _ = start_service_impl();
            });

            // Tray: SOAR lives in the tray; closing the window keeps the
            // service and the session (close-to-tray).
            use tauri::menu::{Menu, MenuItem};
            use tauri::tray::TrayIconBuilder;
            let show = MenuItem::with_id(app, "show", "Show SOAR", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "Quit SOAR", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &quit])?;
            TrayIconBuilder::with_id("main-tray")
                .icon(app.default_window_icon().unwrap().clone())
                .tooltip("SOAR - Security Orchestration Platform")
                .menu(&menu)
                .on_menu_event(|app, event| {
                    if event.id.as_ref() == "show" {
                        if let Some(w) = app.get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.set_focus();
                        }
                    } else if event.id.as_ref() == "quit" {
                        app.exit(0);
                    }
                })
                .on_tray_icon_event(|tray, event| {
                    // Left-click / double-click restores the window.
                    if let tauri::tray::TrayIconEvent::Click { button: tauri::tray::MouseButton::Left, button_state: tauri::tray::MouseButtonState::Up, .. } = event {
                        if let Some(w) = tray.app_handle().get_webview_window("main") {
                            let _ = w.show();
                            let _ = w.set_focus();
                        }
                    }
                })
                .build(app)?;

            Ok(())
        })
        .on_window_event(|window, event| {
            // Close-to-tray: the X control hides the window; the service and
            // the session keep running. Quit lives in the tray menu.
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                let _ = window.hide();
                api.prevent_close();
            }
        })
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}

/// Locate the staged service binary: next to the UI executable when
/// installed, or the Tauri binaries folder in dev builds (both the plain
/// and target-triple-suffixed sidecar names are probed).
fn service_binary_path() -> Option<std::path::PathBuf> {
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            let p = dir.join("soar-service.exe");
            if p.exists() {
                return Some(p);
            }
        }
    }
    let dev = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("binaries");
    for name in ["soar-service.exe", "soar-service-x86_64-pc-windows-msvc.exe"] {
        let p = dev.join(name);
        if p.exists() {
            return Some(p);
        }
    }
    None
}

#[tauri::command]
fn start_service() -> Result<String, String> {
    start_service_impl()
}

/// Native save dialog, then write the contents. Returns the chosen path so
/// the UI can toast it. Exports (CSV / markdown reports) go through here on
/// desktop instead of browser blob downloads.
#[tauri::command]
fn save_text_file(file_name: String, contents: String) -> Result<String, String> {
    let Some(path) = rfd::FileDialog::new()
        .set_file_name(&file_name)
        .save_file()
    else {
        return Err("save cancelled".into());
    };
    std::fs::write(&path, contents.as_bytes())
        .map_err(|err| format!("failed to write {}: {err}", path.display()))?;
    Ok(path.display().to_string())
}

/// Start the background service: `net start SOAR` when the Windows service
/// exists (Phase 6 registers it with a DACL), otherwise spawn the staged
/// binary. Returns a human-readable outcome either way — the UI's repair
/// screen polls `service_status` for the real health, never this result.
fn start_service_impl() -> Result<String, String> {
    // 1. Registered Windows service (created by the Phase 6 installer).
    let net = std::process::Command::new("net")
        .args(["start", "SOAR"])
        .creation_flags(0x0800_0000) // CREATE_NO_WINDOW
        .output();
    if let Ok(out) = net {
        let stdout = String::from_utf8_lossy(&out.stdout).to_string();
        let already = stdout.contains("already been started");
        if out.status.success() || already {
            return Ok(if already {
                "service already running".into()
            } else {
                "started Windows service".into()
            });
        }
        // Fall through to the staged binary when no such service exists.
    }

    // 2. Staged sidecar binary.
    let Some(path) = service_binary_path() else {
        return Err("service binary not found (neither installed nor staged)".into());
    };
    let child = std::process::Command::new(&path)
        .arg("run")
        .creation_flags(0x0800_0000) // CREATE_NO_WINDOW: detached background service
        .spawn()
        .map_err(|err| format!("failed to spawn {}: {err}", path.display()))?;
    // Intentionally not joined or killed: the service is a background
    // process that outlives the UI window.
    std::mem::forget(child);
    Ok(format!("spawned {}", path.display()))
}
