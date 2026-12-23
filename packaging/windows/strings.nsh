; Tekno LLM Router kurulum programı — arayüz metinleri (Türkçe / İngilizce).
; Bu dosya UTF-8 (BOM'lu) olmalıdır; Unicode NSIS betiği BOM'suz dosyayı ANSI sayar.
; installer.nsi, MUI_LANGUAGE satırlarından SONRA bunu içeri alır.

; ---- Sürüm (edition) sayfası
LangString STR_ED_TITLE ${LANG_TURKISH} "Paket türü seçimi"
LangString STR_ED_TITLE ${LANG_ENGLISH} "Edition"
LangString STR_ED_SUB ${LANG_TURKISH} "Hangi paket türü kurulsun?"
LangString STR_ED_SUB ${LANG_ENGLISH} "Choose which package to install."
LangString STR_ED_INTRO ${LANG_TURKISH} "Kullanım şeklinize uygun paket türünü seçin. Daha sonra kurulumu yeniden çalıştırarak değiştirebilirsiniz."
LangString STR_ED_INTRO ${LANG_ENGLISH} "Pick the edition that fits how you work. You can change it later by running the setup again."
LangString STR_ED_DESKTOP ${LANG_TURKISH} "Masaüstü"
LangString STR_ED_DESKTOP ${LANG_ENGLISH} "Desktop"
LangString STR_ED_DESKTOP_D ${LANG_TURKISH} "Yalnızca tarayıcı arayüzü."
LangString STR_ED_DESKTOP_D ${LANG_ENGLISH} "Browser interface only."
LangString STR_ED_CLI ${LANG_TURKISH} "CLI"
LangString STR_ED_CLI ${LANG_ENGLISH} "CLI"
LangString STR_ED_CLI_D ${LANG_TURKISH} "Komut satırı ve tam ekran metin arayüzü; tarayıcı arayüzü yok."
LangString STR_ED_CLI_D ${LANG_ENGLISH} "Command line and full-screen text interface; no browser interface."
LangString STR_ED_BOTH ${LANG_TURKISH} "Masaüstü + CLI (önerilen)"
LangString STR_ED_BOTH ${LANG_ENGLISH} "Desktop + CLI (recommended)"
LangString STR_ED_BOTH_D ${LANG_TURKISH} "İkisi birden: tarayıcı arayüzü, komut satırı ve metin arayüzü."
LangString STR_ED_BOTH_D ${LANG_ENGLISH} "Both: browser interface, command line and text interface."
LangString STR_ED_AUTOSTART ${LANG_TURKISH} "Windows açılınca arka planda otomatik başlat"
LangString STR_ED_AUTOSTART ${LANG_ENGLISH} "Start in the background when Windows starts"

; ---- Hatalar ve uyarılar
LangString STR_ARCH_ERR ${LANG_TURKISH} "Tekno LLM Router yalnızca 64 bit Windows'ta (x64 veya ARM64) çalışır. 32 bit Windows desteklenmiyor."
LangString STR_ARCH_ERR ${LANG_ENGLISH} "Tekno LLM Router runs only on 64-bit Windows (x64 or ARM64). 32-bit Windows is not supported."
LangString STR_ED_BAD ${LANG_TURKISH} "Geçersiz /EDITION değeri. Geçerli değerler: desktop, cli, desktop-cli."
LangString STR_ED_BAD ${LANG_ENGLISH} "Invalid /EDITION value. Valid values: desktop, cli, desktop-cli."
LangString STR_STOP_Q ${LANG_TURKISH} "Tekno LLM Router şu anda çalışıyor.$\r$\n$\r$\nDevam etmek için bu bilgisayarda çalışan TÜM Tekno LLM Router süreçleri (llm-router.exe ve claude-bridge.exe) durdurulacak. Süren istekler kesilir.$\r$\n$\r$\nDurdurulsun mu?"
LangString STR_STOP_Q ${LANG_ENGLISH} "Tekno LLM Router is running.$\r$\n$\r$\nTo continue, EVERY Tekno LLM Router process on this computer (llm-router.exe and claude-bridge.exe) will be stopped. Requests in progress will be cut off.$\r$\n$\r$\nStop them now?"
LangString STR_STOPPING ${LANG_TURKISH} "Çalışan Tekno LLM Router süreçleri durduruluyor..."
LangString STR_STOPPING ${LANG_ENGLISH} "Stopping running Tekno LLM Router processes..."

; ---- PATH notları ($INSTDIR çalışma anında çözülür)
LangString STR_PATH_ADD_NOTE ${LANG_TURKISH} "Kurulum klasörü kullanıcı PATH değişkenine EKLENMEDİ: mevcut PATH değeri çok uzun (ya da tam okunamadı) ve yazarsak kesilebilirdi. PATH'e hiç dokunulmadı.$\r$\n$\r$\n'llm-router' komutunu her yerden çalıştırmak için bu klasörü elle ekleyin:$\r$\n$INSTDIR$\r$\n$\r$\nWindows'ta: 'Ortam değişkenlerini düzenle' > Kullanıcı değişkenleri > Path > Düzenle > Yeni."
LangString STR_PATH_ADD_NOTE ${LANG_ENGLISH} "The install folder was NOT added to your user PATH: the current PATH value is too long (or could not be read completely) and writing it could truncate it. PATH was left untouched.$\r$\n$\r$\nTo run 'llm-router' from anywhere, add this folder by hand:$\r$\n$INSTDIR$\r$\n$\r$\nIn Windows: 'Edit environment variables' > User variables > Path > Edit > New."
LangString STR_PATH_ADD_LOG ${LANG_TURKISH} "NOT: PATH çok uzun ya da okunamadı, kullanıcı PATH'ine dokunulmadı. Şu klasörü elle ekleyin: $INSTDIR"
LangString STR_PATH_ADD_LOG ${LANG_ENGLISH} "NOTE: PATH is too long or unreadable, user PATH left untouched. Add this folder by hand: $INSTDIR"
LangString STR_PATH_REM_NOTE ${LANG_TURKISH} "Kurulum klasörü kullanıcı PATH değişkeninden KALDIRILMADI: mevcut PATH değeri çok uzun (ya da tam okunamadı) ve yazarsak kesilebilirdi. PATH'e dokunulmadı.$\r$\n$\r$\nŞu girdiyi elle silin:$\r$\n$INSTDIR$\r$\n$\r$\nWindows'ta: 'Ortam değişkenlerini düzenle' > Kullanıcı değişkenleri > Path > Düzenle."
LangString STR_PATH_REM_NOTE ${LANG_ENGLISH} "The install folder was NOT removed from your user PATH: the current PATH value is too long (or could not be read completely) and writing it could truncate it. PATH was left untouched.$\r$\n$\r$\nRemove this entry by hand:$\r$\n$INSTDIR$\r$\n$\r$\nIn Windows: 'Edit environment variables' > User variables > Path > Edit."
LangString STR_PATH_REM_LOG ${LANG_TURKISH} "NOT: PATH çok uzun ya da okunamadı, kullanıcı PATH'ine dokunulmadı. Şu girdiyi elle silin: $INSTDIR"
LangString STR_PATH_REM_LOG ${LANG_ENGLISH} "NOTE: PATH is too long or unreadable, user PATH left untouched. Remove this entry by hand: $INSTDIR"

; ---- Başlat menüsü
LangString STR_SM_STOP ${LANG_TURKISH} "Tekno LLM Router'ı durdur"
LangString STR_SM_STOP ${LANG_ENGLISH} "Stop Tekno LLM Router"
LangString STR_SM_RESET ${LANG_TURKISH} "Yönetim parolasını sıfırla"
LangString STR_SM_RESET ${LANG_ENGLISH} "Reset admin password"
LangString STR_SM_UNINSTALL ${LANG_TURKISH} "Kaldır"
LangString STR_SM_UNINSTALL ${LANG_ENGLISH} "Uninstall"

; ---- Son sayfa
LangString STR_RUN_DESKTOP ${LANG_TURKISH} "Tekno LLM Router'ı başlat (tarayıcıda açılır)"
LangString STR_RUN_DESKTOP ${LANG_ENGLISH} "Start Tekno LLM Router (opens in the browser)"
LangString STR_RUN_CLI ${LANG_TURKISH} "Tekno LLM Router'ı başlat (konsolda metin arayüzü)"
LangString STR_RUN_CLI ${LANG_ENGLISH} "Start Tekno LLM Router (text interface in console)"
LangString STR_UN_FINISH ${LANG_TURKISH} "Tekno LLM Router bilgisayarınızdan kaldırıldı.$\r$\n$\r$\nVERİLERİNİZ SİLİNMEDİ (ayarlar, veritabanı, sağlayıcı anahtarları). Şu klasörlerde duruyor:$\r$\n$PROFILE\.config\llm-router$\r$\n$PROFILE\.local\share\llm-router$\r$\n$\r$\nİhtiyacınız yoksa bu klasörleri elle silebilirsiniz."
LangString STR_UN_FINISH ${LANG_ENGLISH} "Tekno LLM Router was removed from your computer.$\r$\n$\r$\nYOUR DATA WAS NOT DELETED (settings, database, provider keys). It is kept in:$\r$\n$PROFILE\.config\llm-router$\r$\n$PROFILE\.local\share\llm-router$\r$\n$\r$\nDelete these folders by hand if you no longer need them."

; ---- Karşılama / son sayfa ve başlıklar (NSIS'in Türkçe stok metinlerinde yazım hataları
; ve eksik Türkçe harfler var; MUI_*_TEXT tanımlarıyla bunlar yerine geçer)
LangString STR_WELCOME_TEXT ${LANG_TURKISH} "Bu sihirbaz, Tekno LLM Router kurulumunda size yol gösterecek.$\r$\n$\r$\nKurulumu başlatmadan önce çalışan diğer programları kapatmanız önerilir. Böylece bilgisayarı yeniden başlatmadan ilgili sistem dosyaları güncellenebilir.$\r$\n$\r$\nDevam etmek için İleri'ye tıklayın."
LangString STR_WELCOME_TEXT ${LANG_ENGLISH} "Setup will guide you through the installation of Tekno LLM Router.$\r$\n$\r$\nIt is recommended that you close all other applications before starting Setup. This will make it possible to update relevant system files without having to reboot your computer.$\r$\n$\r$\nClick Next to continue."
LangString STR_FINISH_TEXT ${LANG_TURKISH} "Tekno LLM Router bilgisayarınıza kuruldu.$\r$\n$\r$\nKurulumu kapatmak için 'Bitir'e tıklayın."
LangString STR_FINISH_TEXT ${LANG_ENGLISH} "Tekno LLM Router has been installed on your computer.$\r$\n$\r$\nClick Finish to close Setup."
; Tarayıcı içeren paket türlerinde son sayfa: parola ipucu
LangString STR_FINISH_TEXT_BROWSER ${LANG_TURKISH} "Tekno LLM Router bilgisayarınıza kuruldu.$\r$\n$\r$\nYönetim parolasını ilk açılışta tarayıcıda siz belirlersiniz. Unuttuysanız Başlat menüsündeki 'Yönetim parolasını sıfırla' kısayolunu kullanın."
LangString STR_FINISH_TEXT_BROWSER ${LANG_ENGLISH} "Tekno LLM Router has been installed on your computer.$\r$\n$\r$\nYou choose the admin password in the browser on first run. If you forget it, use the 'Reset admin password' shortcut in the Start Menu."
LangString STR_DIR_SUB ${LANG_TURKISH} "Tekno LLM Router'ı kurmak istediğiniz klasörü seçin."
LangString STR_DIR_SUB ${LANG_ENGLISH} "Choose the folder in which to install Tekno LLM Router."
LangString STR_UN_PROGRESS_SUB ${LANG_TURKISH} "Lütfen Tekno LLM Router kaldırılırken bekleyin."
LangString STR_UN_PROGRESS_SUB ${LANG_ENGLISH} "Please wait while Tekno LLM Router is being uninstalled."
LangString STR_UN_DONE_TITLE ${LANG_TURKISH} "Kaldırma tamamlandı"
LangString STR_UN_DONE_TITLE ${LANG_ENGLISH} "Uninstallation Complete"
LangString STR_UN_DONE_SUB ${LANG_TURKISH} "Kaldırma işlemi başarıyla tamamlandı."
LangString STR_UN_DONE_SUB ${LANG_ENGLISH} "Uninstall was completed successfully."
LangString STR_UN_ABORT_TITLE ${LANG_TURKISH} "Kaldırma iptal edildi"
LangString STR_UN_ABORT_TITLE ${LANG_ENGLISH} "Uninstallation Aborted"
LangString STR_UN_ABORT_SUB ${LANG_TURKISH} "Kaldırma işlemi tamamlanamadı."
LangString STR_UN_ABORT_SUB ${LANG_ENGLISH} "Uninstall was not completed successfully."
