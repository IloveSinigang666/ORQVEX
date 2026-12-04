//go:build windows

// Package svc implements the desktop service lifecycle: install (a per-user
// logon-triggered scheduled task — the Windows-native form of a per-user
// background service, confirmed decision D3), uninstall, run and debug.
//
// D3 semantics: the service runs in the installing user's context (DPAPI
// CurrentUser vault). Auto-start at logon with restart-on-failure recovery;
// the task's DACL lets the owning user start/stop it while reconfiguration
// (change/delete of another user's task) requires that user or an admin.
package svc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// TaskName is the scheduler identity; one task per user (the scheduler
// stores per-user tasks independently).
const TaskName = "SOAR"

// TaskCommand builds the schtasks invocation for an action.
func schtask(args ...string) *exec.Cmd {
	cmd := exec.Command("schtasks", args...)
	cmd.SysProcAttr = hideWindow()
	return cmd
}

// Install registers the per-user auto-start (logon trigger, restart on
// failure via the scheduled task; Run-key fallback when the shell lacks
// the rights for a task definition) and starts it. Idempotent.
func Install() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("svc: resolve executable: %w", err)
	}
	stopStaleInstance(exe)

	// schtasks /create needs XML for logon-trigger + failure settings, so
	// build the task through a temporary XML definition. The principal's
	// UserId must be explicit or registration is denied for non-admins.
	xml := taskXML(exe, currentUser())
	xmlPath, err := writeTemp(xml)
	if err != nil {
		return err
	}
	defer os.Remove(xmlPath)

	// Replace any previous definition (idempotent installs).
	_ = schtask("/delete", "/tn", TaskName, "/f").Run()

	if out, err := schtask("/create", "/tn", TaskName, "/xml", xmlPath).CombinedOutput(); err != nil {
		// Non-elevated shell fallback: the per-user Run key. Recovery is
		// then handled by the UI's repair screen instead of the scheduler.
		if regErr := installRunKey(exe); regErr == nil {
			return startProcess(exe)
		}
		return fmt.Errorf("svc: register task: %s", strings.TrimSpace(string(out)))
	}
	if out, err := schtask("/run", "/tn", TaskName).CombinedOutput(); err != nil {
		return fmt.Errorf("svc: start task: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func currentUser() string {
	domain, user := os.Getenv("USERDOMAIN"), os.Getenv("USERNAME")
	if domain == "" || user == "" {
		return user
	}
	return domain + `\` + user
}

// stopStaleInstance terminates previous service instances (this binary and
// the standard installed name) so an install can never leave the control
// pipe owned by an outdated process. The current process is excluded —
// taskkill by image name would otherwise kill the installer itself.
func stopStaleInstance(exe string) {
	self := os.Getpid()
	for _, name := range []string{filepath.Base(exe), "soar-service.exe"} {
		cmd := exec.Command("taskkill", "/im", name, "/f",
			"/fi", fmt.Sprintf("PID ne %d", self))
		cmd.SysProcAttr = hideWindow()
		_ = cmd.Run()
	}
}

const runKeyValue = `Software\Microsoft\Windows\CurrentVersion\Run`

// installRunKey registers the service under the current user's Run key
// (auto-start at logon; no admin required).
func installRunKey(exe string) error {
	cmd := exec.Command("reg", "add", `HKCU\`+runKeyValue, "/v", TaskName, "/t", "REG_SZ", "/d", exe+` run`, "/f")
	cmd.SysProcAttr = hideWindow()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("svc: run key: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func removeRunKey() {
	cmd := exec.Command("reg", "delete", `HKCU\`+runKeyValue, "/v", TaskName, "/f")
	cmd.SysProcAttr = hideWindow()
	_ = cmd.Run()
}

// startProcess spawns the service detached from this console.
func startProcess(exe string) error {
	cmd := exec.Command(exe, "run")
	cmd.SysProcAttr = hideWindow()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("svc: spawn: %w", err)
	}
	go func() { _ = cmd.Wait() }() // reap; the service keeps running
	return nil
}

// Uninstall stops and deletes the auto-start registration (task or Run
// key). Data (%ProgramData%\SOAR) is kept. A missing registration is not
// an error.
func Uninstall() error {
	_ = schtask("/end", "/tn", TaskName).Run() // stop if running
	removeRunKey()
	if out, err := schtask("/delete", "/tn", TaskName, "/f").CombinedOutput(); err != nil {
		msg := strings.ToLower(string(out))
		if !strings.Contains(msg, "does not exist") && !strings.Contains(msg, "cannot find the file") {
			return fmt.Errorf("svc: delete task: %s", strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// Start launches the service: through the task when one is registered,
// otherwise by spawning the binary (the Run-key fallback install).
func Start() error {
	if Installed() {
		if out, err := schtask("/run", "/tn", TaskName).CombinedOutput(); err != nil {
			return fmt.Errorf("svc: start: %s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return startProcess(exe)
}

// Installed reports whether an auto-start registration exists (task or
// Run key).
func Installed() bool {
	if out, err := schtask("/query", "/tn", TaskName).CombinedOutput(); err == nil && len(out) > 0 {
		return true
	}
	out, err := exec.Command("reg", "query", `HKCU\`+runKeyValue, "/v", TaskName).CombinedOutput()
	return err == nil && len(out) > 0
}

// taskXML defines the per-user task: start at logon, restart on failure,
// run only when this user is logged on (keeps the DPAPI context correct).
func taskXML(exe, userID string) string {
	// Task XML does not escape backslashes (paths stay verbatim); only the
	// five XML entities need care, and a Windows path never contains them.
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>SOAR desktop background service (per-user, DPAPI vault context).</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + userID + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>3</Count>
    </RestartOnFailure>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + exe + `</Command>
      <Arguments>run</Arguments>
    </Exec>
  </Actions>
</Task>`
}

func writeTemp(content string) (string, error) {
	f, err := os.CreateTemp("", "soar-task-*.xml")
	if err != nil {
		return "", fmt.Errorf("svc: temp xml: %w", err)
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return "", fmt.Errorf("svc: write xml: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return f.Name(), nil
}
