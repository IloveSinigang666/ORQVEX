; SOAR NSIS installer hooks (tauri bundle.windows.nsis.installerHooks).
; Install: register + start the per-user background service (task when
; elevated, Run-key fallback otherwise). Uninstall: stop + unregister;
; %ProgramData%\SOAR is KEPT (databases, vault keyfile).

!macro NSIS_HOOK_POSTINSTALL
  DetailPrint "Registering the SOAR background service..."
  nsExec::ExecToLog '"$INSTDIR\soar-service.exe" install'
  Pop $0
  DetailPrint "service install exit: $0"
!macroend

!macro NSIS_HOOK_PREUNINSTALL
  DetailPrint "Stopping the SOAR background service..."
  nsExec::Exec 'taskkill /im soar-service.exe /f'
  Pop $0
  nsExec::ExecToLog '"$INSTDIR\soar-service.exe" uninstall'
  Pop $1
  DetailPrint "service uninstall exit: $1"
!macroend

!macro NSIS_HOOK_POSTUNINSTALL
  ; Data at %ProgramData%\SOAR is intentionally kept (alert history,
  ; incident records and the DPAPI-protected vault keyfile survive
  ; reinstalls). Manual removal: rmdir /r "$PROGRAMDATA64\SOAR"
!macroend
