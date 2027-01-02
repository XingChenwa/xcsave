Unicode true

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows you to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
## 
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the wails_tools.nsh file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "my-project" # Default "probe"
## !define INFO_COMPANYNAME    "My Company" # Default "My Company"
## !define INFO_PRODUCTNAME    "My Product Name" # Default "My Product"
## !define INFO_PRODUCTVERSION "1.0.0"     # Overridden by the release script
## !define INFO_COPYRIGHT      "(c) Now, My Company" # Default "© 2026, My Company"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
## !define UNINST_KEY_NAME     "UninstKeyInRegistry"  # Default "${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
## !define WAILS_INSTALL_SCOPE     "user"             # Default "machine" - set to "user" for per-user install ($LOCALAPPDATA) without UAC prompt
####
## Include the wails tools
####
## xcsave installer defaults: per-user install (no UAC), Beta display version,
## and a numeric file version for the Windows version resource.
!ifndef INFO_DISPLAY_VERSION
    !define INFO_DISPLAY_VERSION "1.0.102"
!endif
!ifndef INFO_PRODUCTVERSION
    !define INFO_PRODUCTVERSION "1.0.102.11553"
!endif
!ifndef WAILS_INSTALL_SCOPE
    !define WAILS_INSTALL_SCOPE "user"
!endif
!define UNINST_KEY_NAME "fun.xcsave"
!include "wails_tools.nsh"

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}"
VIFileVersion    "${INFO_PRODUCTVERSION}"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_DISPLAY_VERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "wizard.bmp"
!define MUI_HEADERIMAGE
!define MUI_HEADERIMAGE_RIGHT
!define MUI_HEADERIMAGE_BITMAP "header.bmp"
!define MUI_HEADERIMAGE_UNBITMAP "header.bmp"
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.

!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "运行 xcsave"
!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
# !insertmacro MUI_PAGE_LICENSE "resources\eula.txt" # Adds a EULA page to the installer
!insertmacro MUI_PAGE_DIRECTORY # In which folder install page.
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!insertmacro MUI_UNPAGE_INSTFILES # Uninstalling page

!insertmacro MUI_LANGUAGE "SimpChinese" # Set the Language of the installer

## The following two statements can be used to sign the installer and the uninstaller. The path to the binaries are provided in %1
#!uninstfinalize 'signtool --file "%1"'
#!finalize 'signtool --file "%1"'

Name "${INFO_PRODUCTNAME}"
!ifndef XC_INSTALLER_OUTPUT
    !define XC_INSTALLER_OUTPUT "..\..\..\..\dist\${INFO_PROJECTNAME}-v${INFO_DISPLAY_VERSION}-windows-amd64-setup.exe"
!endif
!if /FileExists "${XC_INSTALLER_OUTPUT}"
    !error "Installer already exists. Use scripts/build-windows-installer.ps1 to build the next release."
!endif
OutFile "${XC_INSTALLER_OUTPUT}"
!if "${WAILS_INSTALL_SCOPE}" == "user"
    InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
!else
    InstallDir "$PROGRAMFILES64\${INFO_COMPANYNAME}\${INFO_PRODUCTNAME}"
!endif
ShowInstDetails show # This will always show the installation details.

Var PreviousDir
Var CloseAttempts
Function .onInit
   !insertmacro wails.checkArchitecture
   SetRegView 64
   ReadRegStr $0 HKCU "${UNINST_KEY}" "DisplayIcon"
   StrCmp $0 "" initDone
   ${GetParent} "$0" $PreviousDir
   ; Preserve explicitly chosen install locations; retire the old default folder.
   StrCmp $PreviousDir "$LOCALAPPDATA\Programs\xcsave Beta" initDone
   StrCpy $INSTDIR $PreviousDir
   initDone:
FunctionEnd

Function CheckProgramFile
    StrCpy $3 0
    IfFileExists "$2" 0 checkFileDone
    ClearErrors
    FileOpen $0 "$2" a
    IfErrors checkFileBusy
    FileClose $0
    Goto checkFileDone
    checkFileBusy:
    StrCpy $3 1
    checkFileDone:
FunctionEnd

Section
    !insertmacro wails.setShellContext

    ; Ask the live client to exit through its draft/task protection. This helper
    ; never launches an editor if no instance is running, and never force-kills.
    InitPluginsDir
    SetOutPath $PLUGINSDIR
    !ifdef ARG_WAILS_AMD64_BINARY
        File /oname=xcsave-close.exe "${ARG_WAILS_AMD64_BINARY}"
    !else
        File /oname=xcsave-close.exe "${ARG_WAILS_ARM64_BINARY}"
    !endif
    requestClose:
        DetailPrint "正在请求 xcsave 保存状态并关闭…"
        nsExec::ExecToStack '"$PLUGINSDIR\xcsave-close.exe" -prepare-install'
        Pop $0
        Pop $1
        StrCpy $CloseAttempts 0
    checkTarget:
        ; Both generations share the same application identity and data folder.
        StrCpy $2 "$INSTDIR\${PRODUCT_EXECUTABLE}"
        Call CheckProgramFile
        StrCmp $3 1 targetBusy
        StrCpy $2 "$INSTDIR\xcsaveps5-desktop-beta.exe"
        Call CheckProgramFile
        StrCmp $3 1 targetBusy
        StrCmp $PreviousDir "" targetReady
        StrCpy $2 "$PreviousDir\xcsaveps5-desktop-beta.exe"
        Call CheckProgramFile
        StrCmp $3 1 targetBusy targetReady
    targetBusy:
        IntOp $CloseAttempts $CloseAttempts + 1
        IntCmp $CloseAttempts 20 closeTimedOut 0 closeTimedOut
        Sleep 500
        Goto checkTarget
    closeTimedOut:
        MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "客户端尚未退出，可能有未保存修改、运行中的模块或任务。请处理客户端中的提示后重试。较旧版本需要先保存并退出一次。" /SD IDCANCEL IDRETRY requestClose
        Abort
    targetReady:
    !insertmacro wails.webview2runtime

    SetOutPath $INSTDIR
    
    !insertmacro wails.files

    ; UI and runtime assets are embedded in the executable. Keep legal notices separately.
    File /r "..\..\..\build\installer\payload\*"

    ; Remove only known legacy delivery files, never user data or arbitrary files.
    Delete "$INSTDIR\xcsaveps5-desktop-beta.exe"
    Delete "$INSTDIR\SOURCE-SECRETS-NOTICE.txt"
    Delete "$INSTDIR\VERSION.txt"
    Delete "$INSTDIR\LICENSE"
    Delete "$INSTDIR\NOTICE"
    StrCmp $PreviousDir "$LOCALAPPDATA\Programs\xcsave Beta" 0 oldFolderDone
    StrCmp $PreviousDir $INSTDIR oldFolderDone
    Delete "$PreviousDir\xcsaveps5-desktop-beta.exe"
    Delete "$PreviousDir\uninstall.exe"
    Delete "$PreviousDir\SOURCE-SECRETS-NOTICE.txt"
    Delete "$PreviousDir\VERSION.txt"
    Delete "$PreviousDir\LICENSE"
    Delete "$PreviousDir\NOTICE"
    RMDir "$PreviousDir"
    oldFolderDone:
    Delete "$SMPROGRAMS\xcsave Beta.lnk"
    Delete "$DESKTOP\xcsave Beta.lnk"
    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols
    ; The client validates this URI and accepts only a catalog module identifier.
    WriteRegStr HKCU "Software\Classes\xcsave" "" "URL:xcsave"
    WriteRegStr HKCU "Software\Classes\xcsave" "URL Protocol" ""
    WriteRegStr HKCU "Software\Classes\xcsave\DefaultIcon" "" '"$INSTDIR\${PRODUCT_EXECUTABLE}",0'
    WriteRegStr HKCU "Software\Classes\xcsave\shell\open\command" "" '"$INSTDIR\${PRODUCT_EXECUTABLE}" -open-url "%1"'

    
    !insertmacro wails.writeUninstaller
    ; Retire the old per-user listing only when both entries point to this install.
    !if "${WAILS_INSTALL_SCOPE}" == "user"
        !define PREVIOUS_UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\cn.uuze${INFO_PRODUCTNAME}"
        ReadRegStr $0 HKCU "${PREVIOUS_UNINST}" "DisplayIcon"
        ReadRegStr $1 HKCU "${UNINST_KEY}" "DisplayIcon"
        StrCmp $0 "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 listingDone
        StrCmp $0 $1 0 listingDone
        DeleteRegKey HKCU "${PREVIOUS_UNINST}"
        listingDone:
        ; Retire the prior identity only for the exact installation we replaced.
        !define PREVIOUS_APP_UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.xiaohaweb.save"
        ReadRegStr $0 HKCU "${PREVIOUS_APP_UNINST}" "DisplayIcon"
        ReadRegStr $1 HKCU "${UNINST_KEY}" "DisplayIcon"
        StrCmp $0 "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 identityListingDone
        StrCmp $0 $1 0 identityListingDone
        DeleteRegKey HKCU "${PREVIOUS_APP_UNINST}"
        identityListingDone:
    !endif
SectionEnd

Section "uninstall" 
    !insertmacro wails.setShellContext

    ; User profiles, WebView2 storage and saves belong to the user.
    Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Delete "$INSTDIR\uninstall.exe"
    Delete "$INSTDIR\licenses\LICENSE.txt"
    Delete "$INSTDIR\licenses\NOTICE.txt"
    RMDir "$INSTDIR\licenses"
    RMDir "$INSTDIR"

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols
    ReadRegStr $0 HKCU "Software\Classes\xcsave\shell\open\command" ""
    StrCmp $0 '"$INSTDIR\${PRODUCT_EXECUTABLE}" -open-url "%1"' removeOwnProtocol
    StrCmp $0 '"$INSTDIR\${PRODUCT_EXECUTABLE}" -show' 0 protocolCleanupDone
    removeOwnProtocol:
    DeleteRegKey HKCU "Software\Classes\xcsave"
    protocolCleanupDone:


    !insertmacro wails.deleteUninstaller
SectionEnd
