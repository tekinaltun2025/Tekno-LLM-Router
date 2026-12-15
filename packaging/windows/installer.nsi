; Tekno LLM Router — Windows kurulum programı (NSIS 3, Unicode, Modern UI 2).
;
; Tek kurulum programı üç sürümü (desktop, cli, desktop-cli) ve iki mimariyi
; (amd64, arm64) içerir; çalışma anında yerel mimari ve seçilen sürüm kurulur.
; Kullanıcı başına kurulur (yönetici hakkı gerekmez).
;
; Bu dosya elle derlenmez: scripts/installer-windows.sh gerekli -D tanımlarını
; verir. Zorunlu tanımlar:
;   VERSION   sürüm (x.y.z)
;   STAGEDIR  <STAGEDIR>\<sürüm>\<mimari>\ altında TeknoLLMRouter içeriği
;   FILELIST  üretilmiş .nsh: RemoveInstalledFiles makrosu + SIZE_<sürüm>_<mimari> (KB)
;   OUTFILE   çıktı .exe yolu
; İsteğe bağlı: COPYRIGHT, ROOTDIR (depo kökü), FORCE_ARCH (yalnız test derlemesi:
; mimari algılamayı atlayıp amd64|arm64 seçer; dağıtım derlemesinde TANIMLANMAZ).
;
; Bu dosya BOM'lu UTF-8'dir (Unicode NSIS, BOM'suz dosyayı ANSI sayar); arayüz
; metinleri strings.nsh içindedir.

Unicode true
SetCompressor /SOLID lzma
SetCompressorDictSize 64

!ifndef VERSION
  !error "VERSION tanimli degil (scripts/installer-windows.sh kullanin)"
!endif
!ifndef STAGEDIR
  !error "STAGEDIR tanimli degil"
!endif
!ifndef FILELIST
  !error "FILELIST tanimli degil"
!endif
!ifndef OUTFILE
  !error "OUTFILE tanimli degil"
!endif
!ifndef ROOTDIR
  !define ROOTDIR "../.."
!endif
!ifndef COPYRIGHT
  !define COPYRIGHT "tekinaltun2025"
!endif

!define APPNAME "Tekno LLM Router"
!define SM_FOLDER "Tekno LLM Router"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\TeknoLLMRouter"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define RUN_VALUE "TeknoLLMRouter"
!define URL_ABOUT "https://github.com/tekinaltun2025/Tekno-LLM-Router"
!define SETUP_LOG "$TEMP\TeknoLLMRouter-setup.log"

Name "${APPNAME}"
OutFile "${OUTFILE}"
BrandingText "${APPNAME} ${VERSION}"
InstallDir "$LOCALAPPDATA\Programs\TeknoLLMRouter"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
RequestExecutionLevel user
ManifestDPIAware true
ShowInstDetails nevershow
ShowUninstDetails nevershow

!include "MUI2.nsh"
!include "nsDialogs.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "FileFunc.nsh"
!include "Sections.nsh"
!include "WinMessages.nsh"

!insertmacro GetParameters
!insertmacro GetOptions

; Dosya listesi + boyutlar (betik tarafindan uretilir)
!include "${FILELIST}"

Var Arch
Var Edition
Var Dialog
Var RadioDesktop
Var RadioCli
Var RadioBoth
Var ChkAutoStart
Var AutoStart
Var WasRunning

; ---------------------------------------------------------------- Arayuz
!define MUI_ICON "${ROOTDIR}/packaging/icons/icon.ico"
!define MUI_UNICON "${ROOTDIR}/packaging/icons/icon.ico"
!define MUI_ABORTWARNING
; Dil penceresi henüz dil seçilmeden açıldığı için iki dilli
!define MUI_LANGDLL_WINDOWTITLE "${APPNAME}"
!define MUI_LANGDLL_INFO "Please select a language.$\r$\nLütfen bir dil seçin."

!define MUI_WELCOMEPAGE_TEXT "$(STR_WELCOME_TEXT)"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${ROOTDIR}/LICENSE"
Page custom EditionPageCreate EditionPageLeave
!define MUI_PAGE_HEADER_SUBTEXT "$(STR_DIR_SUB)"
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE DirectoryLeave
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$(STR_FINISH_TEXT)"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_FUNCTION LaunchRouter
!define MUI_PAGE_CUSTOMFUNCTION_SHOW FinishShow
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!define MUI_PAGE_HEADER_SUBTEXT "$(STR_UN_PROGRESS_SUB)"
!define MUI_INSTFILESPAGE_FINISHHEADER_TEXT "$(STR_UN_DONE_TITLE)"
!define MUI_INSTFILESPAGE_FINISHHEADER_SUBTEXT "$(STR_UN_DONE_SUB)"
!define MUI_INSTFILESPAGE_ABORTHEADER_TEXT "$(STR_UN_ABORT_TITLE)"
!define MUI_INSTFILESPAGE_ABORTHEADER_SUBTEXT "$(STR_UN_ABORT_SUB)"
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TEXT "$(STR_UN_FINISH)"
!insertmacro MUI_UNPAGE_FINISH

; Ilk dil varsayilan/yedek dildir; dil penceresinde sistem dili onseçilir.
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Turkish"

!include "strings.nsh"

; ---------------------------------------------------------------- Surum bilgisi
VIProductVersion "${VERSION}.0"
!macro VersionInfo lang
  VIAddVersionKey /LANG=${lang} "ProductName" "${APPNAME}"
  VIAddVersionKey /LANG=${lang} "FileDescription" "${APPNAME} Setup"
  VIAddVersionKey /LANG=${lang} "FileVersion" "${VERSION}"
  VIAddVersionKey /LANG=${lang} "ProductVersion" "${VERSION}"
  VIAddVersionKey /LANG=${lang} "LegalCopyright" "${COPYRIGHT}"
!macroend
!insertmacro VersionInfo ${LANG_ENGLISH}
!insertmacro VersionInfo ${LANG_TURKISH}

; ---------------------------------------------------------------- Ortak islevler
; StrHas: yigin (ustten) = aranan, samanlik -> 1 | 0 (buyuk/kucuk harf ayrimi yok)
; StopRouterIfRunning: llm-router.exe / claude-bridge.exe calisiyorsa sorar (sessiz
;   kipte sormaz) ve Durdur.bat gibi taskkill /F ile durdurur. Iptal = Abort.
; PathEdit: yigin (ustten) = kip ("add"|"remove"), bildir ("1"|"0").
;   HKCU\Environment\Path icinde $INSTDIR girdisini ekler/siler. Kesilme korumasi:
;   NSIS_MAX_STRLEN 1024 oldugundan deger okunamiyorsa ya da 900+ karakterse
;   YAZILMAZ; kullaniciya elle yapmasi soylenir.
; CheckProc: tasklist ile imaj adini sorgular; calisiyorsa $2 = 1 yapar.
; Yigina once bir nobetci konur: nsExec hata verip cikti itmezse yigin bozulmaz.
!macro CheckProc image un
  Push "@@"
  nsExec::ExecToStack 'tasklist /NH /FI "IMAGENAME eq ${image}"'
  Pop $0
  Pop $1
  ${If} $1 != "@@"
    Pop $3 ; nobetci
  ${EndIf}
  ${If} $0 != "error"
  ${AndIf} $1 != "@@"
    Push $1
    Push "${image}"
    Call ${un}StrHas
    Pop $0
    ${If} $0 == 1
      StrCpy $2 1
    ${EndIf}
  ${EndIf}
!macroend

!macro DefineCommon un

Function ${un}StrHas
  Exch $R0 ; aranan
  Exch
  Exch $R1 ; samanlik
  Push $R2
  Push $R3
  Push $R4
  StrLen $R2 $R0
  StrCpy $R3 0
  ${Do}
    StrCpy $R4 $R1 $R2 $R3
    ${If} $R4 == ""
      StrCpy $R4 0
      ${Break}
    ${EndIf}
    ${If} $R4 == $R0
      StrCpy $R4 1
      ${Break}
    ${EndIf}
    IntOp $R3 $R3 + 1
  ${Loop}
  StrCpy $R0 $R4
  Pop $R4
  Pop $R3
  Pop $R2
  Pop $R1
  Exch $R0 ; sonuc
FunctionEnd

Function ${un}StopRouterIfRunning
  Push $0
  Push $1
  Push $2
  Push $3
  StrCpy $2 0
  !insertmacro CheckProc "llm-router.exe" "${un}"
  !insertmacro CheckProc "claude-bridge.exe" "${un}"
  ${If} $2 == 1
    ${IfNot} ${Silent}
      MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "$(STR_STOP_Q)" /SD IDOK IDOK stop_go
      Pop $3
      Pop $2
      Pop $1
      Pop $0
      Abort
    ${EndIf}
    stop_go:
    DetailPrint "$(STR_STOPPING)"
    StrCpy $WasRunning 1
    nsExec::Exec 'taskkill /IM llm-router.exe /F'
    Pop $0
    nsExec::Exec 'taskkill /IM claude-bridge.exe /F'
    Pop $0
    Sleep 1000
  ${EndIf}
  Pop $3
  Pop $2
  Pop $1
  Pop $0
FunctionEnd

Function ${un}PathEdit
  Exch $R0 ; kip
  Exch
  Exch $R1 ; bildir
  Push $R2
  Push $R3
  Push $R4
  Push $R5
  Push $R6
  Push $R7
  Push $R8
  Push $R9

  ; R2 = kurulum klasoru (sondaki \ olmadan)
  StrCpy $R2 $INSTDIR
  StrCpy $R3 $R2 1 -1
  ${If} $R3 == "\"
    StrCpy $R2 $R2 -1
  ${EndIf}

  ; Mevcut deger: okunabilir mi, hic yok mu, okunamaz mi (1024+ karakter)?
  ClearErrors
  ReadRegStr $R3 HKCU "Environment" "Path"
  ${If} ${Errors}
    StrCpy $R4 0
    StrCpy $R6 0
    enum_loop:
      ClearErrors
      EnumRegValue $R5 HKCU "Environment" $R4
      ${If} ${Errors}
        Goto enum_done
      ${EndIf}
      ${If} $R5 == "Path"
        StrCpy $R6 1
        Goto enum_done
      ${EndIf}
      IntOp $R4 $R4 + 1
      Goto enum_loop
    enum_done:
    ${If} $R6 == 0
      ; Deger hic yok: eklemede bos kabul edilir, silmede is yok
      StrCpy $R3 ""
      ${If} $R0 == "remove"
        Goto pe_done
      ${EndIf}
    ${Else}
      ; Var ama tam okunamadi: ASLA yazma
      ${If} $R0 == "add"
        Goto pe_note
      ${ElseIf} $R1 == "1"
        Goto pe_note
      ${EndIf}
      Goto pe_done
    ${EndIf}
  ${EndIf}

  ; Girdileri tara: R5 = yeniden kurulan deger, R8 = bulundu, R9 = tutulan sayisi
  StrLen $R4 $R3
  Push $R4 ; ozgun uzunluk
  StrCpy $R3 "$R3;"
  StrCpy $R5 ""
  StrCpy $R6 ""
  StrCpy $R7 0
  StrCpy $R8 0
  StrCpy $R9 0
  scan_loop:
    StrCpy $R4 $R3 1 $R7
    ${If} $R4 == ""
      Goto scan_done
    ${EndIf}
    IntOp $R7 $R7 + 1
    ${If} $R4 != ";"
      StrCpy $R6 "$R6$R4"
      Goto scan_loop
    ${EndIf}
    ${If} $R6 == $R2
    ${OrIf} $R6 == "$R2\"
      StrCpy $R8 1
    ${Else}
      ${If} $R9 == 0
        StrCpy $R5 $R6
      ${Else}
        StrCpy $R5 "$R5;$R6"
      ${EndIf}
      IntOp $R9 $R9 + 1
    ${EndIf}
    StrCpy $R6 ""
    Goto scan_loop
  scan_done:
  Pop $R4 ; ozgun uzunluk

  ${If} $R0 == "add"
    ${If} $R8 == 1
      Goto pe_done
    ${EndIf}
    ; R5 simdi ozgun degerle ayni
    ${If} $R5 == ""
      StrCpy $R6 $R2
    ${Else}
      StrCpy $R6 $R5 1 -1
      ${If} $R6 == ";"
        StrCpy $R6 "$R5$R2"
      ${Else}
        StrCpy $R6 "$R5;$R2"
      ${EndIf}
    ${EndIf}
    StrLen $R7 $R6
    ${If} $R4 >= 900
    ${OrIf} $R7 >= 1000
      Goto pe_note
    ${EndIf}
    StrCpy $R5 $R6
  ${Else}
    ${If} $R8 == 0
      Goto pe_done
    ${EndIf}
    ${If} $R4 >= 900
      Goto pe_note
    ${EndIf}
  ${EndIf}

  ; Yaz (yalnizca tam okunan degerden uretilen, kesilmemis deger)
  ${If} $R5 == ""
    DeleteRegValue HKCU "Environment" "Path"
  ${Else}
    WriteRegExpandStr HKCU "Environment" "Path" $R5
  ${EndIf}
  System::Call 'user32::SendMessageTimeoutW(i 0xffff, i ${WM_SETTINGCHANGE}, i 0, t "Environment", i 2, i 5000, *i .r0)'
  Goto pe_done

  pe_note:
  ${If} $R0 == "add"
    DetailPrint "$(STR_PATH_ADD_LOG)"
    ${If} ${Silent}
      Push "$(STR_PATH_ADD_LOG)"
      Call ${un}AppendLog
    ${Else}
      MessageBox MB_OK|MB_ICONINFORMATION "$(STR_PATH_ADD_NOTE)" /SD IDOK
    ${EndIf}
  ${Else}
    DetailPrint "$(STR_PATH_REM_LOG)"
    ${If} ${Silent}
      Push "$(STR_PATH_REM_LOG)"
      Call ${un}AppendLog
    ${Else}
      MessageBox MB_OK|MB_ICONINFORMATION "$(STR_PATH_REM_NOTE)" /SD IDOK
    ${EndIf}
  ${EndIf}

  pe_done:
  Pop $R9
  Pop $R8
  Pop $R7
  Pop $R6
  Pop $R5
  Pop $R4
  Pop $R3
  Pop $R2
  Pop $R1
  Pop $R0
FunctionEnd

; AppendLog: yigindaki satiri sessiz kip gunlugune (UTF-16LE) ekler.
Function ${un}AppendLog
  Exch $R0
  Push $R1
  Push $R2
  StrCpy $R1 ""
  IfFileExists "${SETUP_LOG}" +2 0
    StrCpy $R1 new
  FileOpen $R2 "${SETUP_LOG}" a
  ${If} $R2 != ""
    ${If} $R1 == new
      FileWriteWord $R2 65279
    ${EndIf}
    FileSeek $R2 0 END
    FileWriteUTF16LE $R2 "$R0$\r$\n"
    FileClose $R2
  ${EndIf}
  Pop $R2
  Pop $R1
  Pop $R0
FunctionEnd

!macroend
!insertmacro DefineCommon ""
!insertmacro DefineCommon "un."

; ---------------------------------------------------------------- Kurulum bolumu
!macro CopyEdition arch
  ${If} $Edition == "desktop"
    File /r "${STAGEDIR}/desktop/${arch}/*.*"
  ${ElseIf} $Edition == "cli"
    File /r "${STAGEDIR}/cli/${arch}/*.*"
  ${Else}
    File /r "${STAGEDIR}/desktop-cli/${arch}/*.*"
  ${EndIf}
!macroend

Section "-Main" SecMain
  SetShellVarContext current
  SetOverwrite on

  Call StopRouterIfRunning
  Call CleanPrevious

  SetOutPath "$INSTDIR"
  ${If} $Arch == "arm64"
    !insertmacro CopyEdition arm64
  ${Else}
    !insertmacro CopyEdition amd64
  ${EndIf}
  CreateDirectory "$INSTDIR\data"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  ; Baslat menusu
  CreateDirectory "$SMPROGRAMS\${SM_FOLDER}"
  SetOutPath "$INSTDIR"
  ; cli: metin arayuzu (.bat, konsol gorunur). Tarayicili turler: pencere acmayan baslatici exe.
  ${If} $Edition == "cli"
    CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\${APPNAME}.lnk" "$INSTDIR\Tekno LLM Router.bat" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL
  ${Else}
    CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\${APPNAME}.lnk" "$INSTDIR\Tekno LLM Router.exe" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL
  ${EndIf}
  ${If} $Edition == "desktop-cli"
    CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\${APPNAME} Terminal.lnk" "$INSTDIR\Tekno LLM Router Terminal.bat" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL
  ${EndIf}
  ${If} $Edition != "cli"
    CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\$(STR_SM_RESET).lnk" "$INSTDIR\Yonetim parolasini sifirla.bat" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL
  ${EndIf}
  CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\$(STR_SM_STOP).lnk" "$INSTDIR\Durdur.bat" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL
  CreateShortCut "$SMPROGRAMS\${SM_FOLDER}\$(STR_SM_UNINSTALL).lnk" "$INSTDIR\uninstall.exe" "" "$INSTDIR\icon.ico" 0 SW_SHOWNORMAL

  ; PATH: yalnız cli ve desktop-cli; desktop'ta (varsa) girdi silinir
  ${If} $Edition == "desktop"
    ReadRegStr $0 HKCU "${UNINST_KEY}" "Edition"
    StrCpy $1 0
    ${If} $0 == "cli"
    ${OrIf} $0 == "desktop-cli"
      StrCpy $1 1
    ${EndIf}
    Push $1
    Push "remove"
    Call PathEdit
  ${Else}
    Push 0
    Push "add"
    Call PathEdit
  ${EndIf}

  ; Kaldirma kaydi
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${APPNAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\icon.ico"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegStr HKCU "${UNINST_KEY}" "URLInfoAbout" "${URL_ABOUT}"
  WriteRegStr HKCU "${UNINST_KEY}" "Edition" "$Edition"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallerLanguage" "$LANGUAGE"

  ; Windows oturum acilisinda arka planda baslat (pencere ve tarayici acmaz)
  ${If} $AutoStart == 1
    ${If} $Edition == "cli"
      WriteRegStr HKCU "${RUN_KEY}" "${RUN_VALUE}" '"$INSTDIR\llm-router-launch.exe" --no-browser'
    ${Else}
      WriteRegStr HKCU "${RUN_KEY}" "${RUN_VALUE}" '"$INSTDIR\Tekno LLM Router.exe" --no-browser'
    ${EndIf}
  ${Else}
    DeleteRegValue HKCU "${RUN_KEY}" "${RUN_VALUE}"
  ${EndIf}

  ; Kurulum router'i durdurduysa ya da otomatik baslatma aciksa sunucuyu simdi gizli baslat
  ${If} $AutoStart == 1
  ${OrIf} $WasRunning == 1
    SetOutPath "$INSTDIR"
    ${If} $Edition == "cli"
      Exec '"$INSTDIR\llm-router-launch.exe" --no-browser'
    ${Else}
      Exec '"$INSTDIR\Tekno LLM Router.exe" --no-browser'
    ${EndIf}
  ${EndIf}
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" $0
SectionEnd

; ---------------------------------------------------------------- Kurulum islevleri
Function .onInit
  !insertmacro MUI_LANGDLL_DISPLAY

  ; Mimari: ARM64 yerel -> arm64, x64 -> amd64, aksi halde durdur
  !ifdef FORCE_ARCH
    StrCpy $Arch "${FORCE_ARCH}"
  !else
    ${If} ${IsNativeARM64}
      StrCpy $Arch "arm64"
    ${ElseIf} ${RunningX64}
      StrCpy $Arch "amd64"
    ${Else}
      MessageBox MB_OK|MB_ICONSTOP "$(STR_ARCH_ERR)" /SD IDOK
      SetErrorLevel 3
      Quit
    ${EndIf}
  !endif

  ; Varsayilan sürüm; kuruluysa kurulu olan
  StrCpy $Edition "desktop-cli"
  ReadRegStr $0 HKCU "${UNINST_KEY}" "Edition"
  ${If} $0 == "desktop"
    StrCpy $Edition "desktop"
  ${ElseIf} $0 == "cli"
    StrCpy $Edition "cli"
  ${ElseIf} $0 == "desktop-cli"
    StrCpy $Edition "desktop-cli"
  ${EndIf}

  ; /EDITION=desktop|cli|desktop-cli
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/EDITION=" $1
  ${IfNot} ${Errors}
    ${If} $1 == "desktop"
      StrCpy $Edition "desktop"
    ${ElseIf} $1 == "cli"
      StrCpy $Edition "cli"
    ${ElseIf} $1 == "desktop-cli"
      StrCpy $Edition "desktop-cli"
    ${Else}
      MessageBox MB_OK|MB_ICONSTOP "$(STR_ED_BAD)" /SD IDOK
      SetErrorLevel 2
      Quit
    ${EndIf}
  ${EndIf}

  ; Windows ile birlikte baslat: varsayilan acik; /AUTOSTART=0 kapatir, /AUTOSTART=1 acar
  StrCpy $AutoStart 1
  StrCpy $WasRunning 0
  ClearErrors
  ${GetOptions} $0 "/AUTOSTART=" $1
  ${IfNot} ${Errors}
    ${If} $1 == "0"
      StrCpy $AutoStart 0
    ${EndIf}
  ${EndIf}

  Call UpdateSectionSize
FunctionEnd

; Dizin sayfasinda gorunen "gereken alan" secilen sürüm+mimariye gore ayarlanir.
Function UpdateSectionSize
  ${If} $Arch == "arm64"
    ${If} $Edition == "desktop"
      SectionSetSize ${SecMain} ${SIZE_desktop_arm64}
    ${ElseIf} $Edition == "cli"
      SectionSetSize ${SecMain} ${SIZE_cli_arm64}
    ${Else}
      SectionSetSize ${SecMain} ${SIZE_desktop-cli_arm64}
    ${EndIf}
  ${Else}
    ${If} $Edition == "desktop"
      SectionSetSize ${SecMain} ${SIZE_desktop_amd64}
    ${ElseIf} $Edition == "cli"
      SectionSetSize ${SecMain} ${SIZE_cli_amd64}
    ${Else}
      SectionSetSize ${SecMain} ${SIZE_desktop-cli_amd64}
    ${EndIf}
  ${EndIf}
FunctionEnd

Function EditionPageCreate
  !insertmacro MUI_HEADER_TEXT "$(STR_ED_TITLE)" "$(STR_ED_SUB)"
  nsDialogs::Create 1018
  Pop $Dialog
  ${If} $Dialog == error
    Abort
  ${EndIf}

  ${NSD_CreateLabel} 0 0 100% 20u "$(STR_ED_INTRO)"
  Pop $0

  ${NSD_CreateFirstRadioButton} 8u 28u 96% 11u "$(STR_ED_DESKTOP)"
  Pop $RadioDesktop
  ${NSD_CreateLabel} 22u 40u 92% 12u "$(STR_ED_DESKTOP_D)"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 8u 58u 96% 11u "$(STR_ED_CLI)"
  Pop $RadioCli
  ${NSD_CreateLabel} 22u 70u 92% 12u "$(STR_ED_CLI_D)"
  Pop $0

  ${NSD_CreateAdditionalRadioButton} 8u 88u 96% 11u "$(STR_ED_BOTH)"
  Pop $RadioBoth
  ${NSD_CreateLabel} 22u 100u 92% 12u "$(STR_ED_BOTH_D)"
  Pop $0

  ${If} $Edition == "desktop"
    ${NSD_Check} $RadioDesktop
  ${ElseIf} $Edition == "cli"
    ${NSD_Check} $RadioCli
  ${Else}
    ${NSD_Check} $RadioBoth
  ${EndIf}

  ${NSD_CreateCheckbox} 8u 116u 96% 10u "$(STR_ED_AUTOSTART)"
  Pop $ChkAutoStart
  ${If} $AutoStart == 1
    ${NSD_Check} $ChkAutoStart
  ${EndIf}

  nsDialogs::Show
FunctionEnd

Function EditionPageLeave
  ${NSD_GetState} $RadioDesktop $0
  ${NSD_GetState} $RadioCli $1
  ${NSD_GetState} $ChkAutoStart $2
  ${If} $2 == ${BST_CHECKED}
    StrCpy $AutoStart 1
  ${Else}
    StrCpy $AutoStart 0
  ${EndIf}
  ${If} $0 == ${BST_CHECKED}
    StrCpy $Edition "desktop"
  ${ElseIf} $1 == ${BST_CHECKED}
    StrCpy $Edition "cli"
  ${Else}
    StrCpy $Edition "desktop-cli"
  ${EndIf}
  Call UpdateSectionSize
FunctionEnd

; Dizin sayfasindan cikarken (Ileri): router calisiyorsa burada sorulur;
; Iptal = sayfada kal. Sessiz kipte sayfalar atlandigindan bolum de cagirir.
Function DirectoryLeave
  Call StopRouterIfRunning
FunctionEnd

Function FinishShow
  GetDlgItem $0 $mui.FinishPage 1203
  ${If} $Edition == "cli"
    SendMessage $0 ${WM_SETTEXT} 0 "STR:$(STR_RUN_CLI)"
  ${Else}
    SendMessage $0 ${WM_SETTEXT} 0 "STR:$(STR_RUN_DESKTOP)"
    ; Tarayici iceren paket turlerinde parola ipucu satiri
    SendMessage $mui.FinishPage.Text ${WM_SETTEXT} 0 "STR:$(STR_FINISH_TEXT_BROWSER)"
  ${EndIf}
FunctionEnd

; Ana baslatici: desktop* = "Tekno LLM Router.exe" (pencere acmaz, tarayici), cli = metin arayuzu (.bat).
Function LaunchRouter
  SetOutPath "$INSTDIR"
  ${If} $Edition == "cli"
    ExecShell "open" "$INSTDIR\Tekno LLM Router.bat" "" SW_SHOWNORMAL
  ${Else}
    ExecShell "open" "$INSTDIR\Tekno LLM Router.exe" "" SW_SHOWNORMAL
  ${EndIf}
FunctionEnd

; Onceki kurulumu (baska sürüm ya da baska klasor olabilir) temizler: baslaticilar,
; kisayollar, dosyalar. Kullanici verisine dokunmaz.
Function CleanPrevious
  ReadRegStr $R0 HKCU "${UNINST_KEY}" "InstallLocation"
  ReadRegStr $R1 HKCU "${UNINST_KEY}" "Edition"
  StrCpy $R2 0
  ${If} $R1 == "cli"
  ${OrIf} $R1 == "desktop-cli"
    StrCpy $R2 1
  ${EndIf}

  SetShellVarContext current
  Delete "$SMPROGRAMS\${SM_FOLDER}\*.lnk"
  RMDir "$SMPROGRAMS\${SM_FOLDER}"

  ; Hedef klasordeki bilinen dosyalar (tum sürümlerin birlesimi)
  !insertmacro RemoveInstalledFiles

  ; Baska klasordeki eski kurulum
  ${If} $R0 != ""
  ${AndIf} $R0 != $INSTDIR
    Push $INSTDIR
    StrCpy $INSTDIR $R0
    !insertmacro RemoveInstalledFiles
    Delete "$INSTDIR\uninstall.exe"
    RMDir "$INSTDIR"
    Push $R2
    Push "remove"
    Call PathEdit
    Pop $INSTDIR
  ${EndIf}
FunctionEnd

; ---------------------------------------------------------------- Kaldirma
Function un.onInit
  ReadRegStr $0 HKCU "${UNINST_KEY}" "InstallerLanguage"
  ${If} $0 != ""
    StrCpy $LANGUAGE $0
  ${EndIf}
  Call un.StopRouterIfRunning
FunctionEnd

Section "Uninstall"
  SetShellVarContext current

  ReadRegStr $R1 HKCU "${UNINST_KEY}" "Edition"
  StrCpy $R2 0
  ${If} $R1 == "cli"
  ${OrIf} $R1 == "desktop-cli"
    StrCpy $R2 1
  ${EndIf}

  Delete "$SMPROGRAMS\${SM_FOLDER}\*.lnk"
  RMDir "$SMPROGRAMS\${SM_FOLDER}"

  !insertmacro RemoveInstalledFiles
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"

  Push $R2
  Push "remove"
  Call un.PathEdit

  DeleteRegValue HKCU "${RUN_KEY}" "${RUN_VALUE}"
  DeleteRegKey HKCU "${UNINST_KEY}"
SectionEnd
