; Builds the Windows installer. Run it with: wails3 package
; It installs for the current user only, so Windows never asks for an administrator.
;
; People see Slipstream's own setup window (setupservice.go and frontend/src/setup).
; This opens it, and the window runs this same file again with /S to do the work.
; The plain pages below only appear if that window can't open.
Unicode true
SetCompressor /SOLID lzma

!include "wails_tools.nsh"
!include "MUI2.nsh"

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
; An update goes where the last version went.
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "Open Slipstream"

!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Windows keeps a running program's file locked, so opening it for writing fails.
!macro waitUntilClosed
    ${If} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${Do}
        ClearErrors
        FileOpen $0 "$INSTDIR\${PRODUCT_EXECUTABLE}" a
        ${IfNot} ${Errors}
            FileClose $0
            ${ExitDo}
        ${EndIf}
        ${If} ${Silent}
            SetErrorLevel 5
            Quit
        ${EndIf}
        MessageBox MB_RETRYCANCEL|MB_ICONINFORMATION "Slipstream is open. Close it, then choose Retry." IDRETRY +3
        SetErrorLevel 5
        Quit
    ${Loop}
    ${EndIf}
!macroend

; Opens the setup window from the copy of the app in $PLUGINSDIR, and leaves when it
; closes. It only carries on from here if the window could not open.
!macro openWindow ARGUMENTS
    ClearErrors
    ExecWait '"$PLUGINSDIR\${PRODUCT_EXECUTABLE}" --setup ${ARGUMENTS}' $0
    ${IfNot} ${Errors}
    ${AndIf} $0 == 0
        ; The browser part can take a moment to let go of its files.
        SetOutPath $TEMP
        ${ForEach} $1 1 20 + 1
            RMDir /r "$PLUGINSDIR\view"
            ${IfNot} ${FileExists} "$PLUGINSDIR\view\*.*"
                ${ExitFor}
            ${EndIf}
            Sleep 250
        ${Next}
        Quit
    ${EndIf}
!macroend

; The window needs WebView2. Windows 11 has it, but an older Windows 10 may not.
Function getWebView
    !insertmacro wails.webview2runtime
FunctionEnd

Function .onInit
    !insertmacro wails.checkArchitecture
    ${IfNot} ${Silent}
        InitPluginsDir
        Call getWebView
        SetOutPath $PLUGINSDIR
        !insertmacro wails.files
        !insertmacro openWindow 'install "$EXEPATH" "$INSTDIR" "${INFO_PRODUCTVERSION}"'
    ${EndIf}
FunctionEnd

Function un.onInit
    ${IfNot} ${Silent}
        InitPluginsDir
        ; The app has already asked when it starts this with /NOW.
        StrCpy $2 "ask"
        ${GetParameters} $0
        ClearErrors
        ${GetOptions} $0 "/NOW" $1
        ${IfNot} ${Errors}
            StrCpy $2 "now"
        ${EndIf}
        CopyFiles /SILENT "$INSTDIR\${PRODUCT_EXECUTABLE}" "$PLUGINSDIR"
        !insertmacro openWindow 'remove "$INSTDIR\uninstall.exe" "$INSTDIR" "${INFO_PRODUCTVERSION}" $2'
    ${EndIf}
FunctionEnd

Section
    !insertmacro wails.setShellContext
    ; The app updates itself while it runs, by starting this with /UPDATE.
    StrCpy $3 "no"
    ${GetParameters} $0
    ClearErrors
    ${GetOptions} $0 "/UPDATE" $1
    ${IfNot} ${Errors}
        StrCpy $3 "yes"
    ${EndIf}
    ${If} $3 == "no"
        !insertmacro waitUntilClosed
    ${EndIf}
    !insertmacro wails.webview2runtime

    ; Unpack beside the old version and then swap them, so there is always a whole app
    ; here. Windows lets a running program be renamed, though not replaced.
    ClearErrors
    SetOutPath "$INSTDIR\new"
    !insertmacro wails.files
    SetOutPath $INSTDIR
    ${If} ${Errors}
    ${OrIfNot} ${FileExists} "$INSTDIR\new\${PRODUCT_EXECUTABLE}"
        RMDir /r "$INSTDIR\new"
        SetErrorLevel 6
        Quit
    ${EndIf}
    Delete "$INSTDIR\slipstream-*.old"
    StrCpy $2 ""
    ${If} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
        ${ForEach} $1 1 99 + 1
            ${IfNot} ${FileExists} "$INSTDIR\slipstream-$1.old"
                StrCpy $2 "$INSTDIR\slipstream-$1.old"
                ${ExitFor}
            ${EndIf}
        ${Next}
        Rename "$INSTDIR\${PRODUCT_EXECUTABLE}" $2
    ${EndIf}
    ClearErrors
    Rename "$INSTDIR\new\${PRODUCT_EXECUTABLE}" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${If} ${Errors}
        ${If} $2 != ""
            Rename $2 "$INSTDIR\${PRODUCT_EXECUTABLE}"
        ${EndIf}
        RMDir /r "$INSTDIR\new"
        SetErrorLevel 6
        Quit
    ${EndIf}
    RMDir "$INSTDIR\new"
    ${If} $2 != ""
        Delete $2 ; fails if it is running, and then the app removes it next time
    ${EndIf}

    File "/oname=LICENSE.txt" "..\..\..\LICENSE"
    File "..\..\..\bin\THIRD-PARTY-NOTICES.txt"

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${GetParameters} $0
    ClearErrors
    ${GetOptions} $0 "/DESKTOP" $1
    ${IfNot} ${Errors}
        CreateShortcut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    ${EndIf}

    !insertmacro wails.writeUninstaller
    WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
    ; Count only the app, and not a copy an update has just moved aside.
    ${GetSize} "$INSTDIR" "/M=${PRODUCT_EXECUTABLE} /S=0K" $0 $1 $2
    WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" $0
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
    WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext
    !insertmacro waitUntilClosed

    ; Only what the installer put there. The folder may hold other things, because
    ; the user can pick any folder to install into.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\slipstream-*.old"
    Delete "$INSTDIR\LICENSE.txt"
    Delete "$INSTDIR\THIRD-PARTY-NOTICES.txt"
    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
    ; The browser part's cache, which it can hold on to for a moment. Settings are kept.
    ${ForEach} $1 1 20 + 1
        RMDir /r "$APPDATA\${PRODUCT_EXECUTABLE}"
        ${IfNot} ${FileExists} "$APPDATA\${PRODUCT_EXECUTABLE}\*.*"
            ${ExitFor}
        ${EndIf}
        Sleep 250
    ${Next}

    !insertmacro wails.deleteUninstaller
    SetOutPath $TEMP ; Windows won't remove a folder that is in use
    RMDir "$INSTDIR"
SectionEnd
