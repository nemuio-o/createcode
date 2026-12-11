; NSIS installer for the CreateCode desktop app.
;
; Per-user install (no elevation): $LOCALAPPDATA\Programs\CreateCode.
; Built by .github/workflows/release-desktop.yml with:
;   makensis -DVERSION=<version> -DSRCDIR=<repo root> -DOUTDIR=<output dir> \
;            packaging/windows/createcode.nsi

Unicode true

!ifndef VERSION
  !define VERSION "0.0.0"
!endif
!ifndef SRCDIR
  !define SRCDIR "."
!endif
!ifndef OUTDIR
  !define OUTDIR "."
!endif

!define APP_NAME "CreateCode"
!define APP_EXE "CreateCode.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\CreateCode"

Name "${APP_NAME}"
OutFile "${OUTDIR}\CreateCode_${VERSION}_windows_amd64_setup.exe"
InstallDir "$LOCALAPPDATA\Programs\CreateCode"
InstallDirRegKey HKCU "Software\CreateCode" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"

!define MUI_ABORTWARNING

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "Install"
  SetOutPath "$INSTDIR"
  File "${SRCDIR}\desktop\dist\CreateCode.exe"
  File "${SRCDIR}\LICENSE"
  File "${SRCDIR}\README.md"

  WriteRegStr HKCU "Software\CreateCode" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "CreateCode contributors"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" "$INSTDIR\Uninstall.exe"
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1

  CreateDirectory "$SMPROGRAMS\CreateCode"
  CreateShortcut "$SMPROGRAMS\CreateCode\CreateCode.lnk" "$INSTDIR\${APP_EXE}"

  WriteUninstaller "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\CreateCode\CreateCode.lnk"
  RMDir "$SMPROGRAMS\CreateCode"

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "Software\CreateCode"
SectionEnd
