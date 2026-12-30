; The Windows installer. It carries plugyard.exe and lets that program install
; itself, so that everything it does is tested as Go code. It installs for the
; current user and needs no administrator rights. "plugyard uninstall" removes it.
;
;   makensis -DVERSION=v1.3.0 -DPROGRAM=plugyard.exe -DOUTPUT=setup.exe installer/windows.nsi
;
; Run it with /S to install without questions, /RESTART to also restart what is
; running, and /D=C:\folder, as the last argument, to choose the folder.
Unicode true
ManifestDPIAware true
RequestExecutionLevel user
SetCompressor /SOLID lzma
!include MUI2.nsh
!include FileFunc.nsh
!include LogicLib.nsh

Name "Plugyard"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\plugyard"
BrandingText "Plugyard ${VERSION}"
ShowInstDetails show

!define MUI_ICON "..\internal\desktop\icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Install Plugyard ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Plugyard simulates EV chargers, so that you can test a CSMS without hardware. Use it in your browser or in a terminal.$\r$\n$\r$\nThis adds Plugyard to your Start menu and to your PATH. It needs no administrator rights.$\r$\n$\r$\nIf Plugyard is already installed, it is updated. Your chargers and files are kept."
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open Plugyard in your browser"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenPlugyard
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_LANGUAGE "English"

Section
  InitPluginsDir
  SetOutPath $PLUGINSDIR
  File "/oname=plugyard.exe" "${PROGRAM}"
  StrCpy $R0 ""

  nsExec::ExecToStack /OEM '"$PLUGINSDIR\plugyard.exe" desktop install "$INSTDIR" --check'
  Pop $0
  Pop $1
  ${If} $0 != 0
    DetailPrint "$1"
    MessageBox MB_ICONSTOP|MB_OK "Plugyard could not be installed. Nothing was changed.$\r$\n$\r$\n$1" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  ${If} $1 != ""
    ${GetParameters} $2
    ClearErrors
    ${GetOptions} $2 "/RESTART" $3
    ${If} ${Errors}
      MessageBox MB_ICONQUESTION|MB_OKCANCEL "$1$\r$\nTo install, they are stopped and started again on ${VERSION}." /SD IDCANCEL IDOK restart
      DetailPrint "$1"
      DetailPrint "Nothing was changed."
      SetErrorLevel 1
      Abort
      restart:
    ${EndIf}
    StrCpy $R0 "--restart"
  ${EndIf}

  nsExec::ExecToLog /OEM '"$PLUGINSDIR\plugyard.exe" desktop install "$INSTDIR" $R0'
  Pop $0
  ${If} $0 != 0
    MessageBox MB_ICONSTOP|MB_OK "Plugyard was not installed completely. The details say what went wrong." /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
SectionEnd

Function OpenPlugyard
  nsExec::Exec '"$INSTDIR\plugyard.exe" ui --background'
  Pop $0
FunctionEnd
