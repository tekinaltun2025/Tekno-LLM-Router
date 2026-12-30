#!/usr/bin/env bash
# Tekno LLM Router — çok platformlu, üç sürümlü paket üretir (Windows, Linux, macOS).
#
# Sürümler (Go build etiketleri; ayrıntı: docs/KOD-HARITASI.md "Sürümler"):
#   desktop      etiket "nocli"  sunucu + tarayıcı arayüzü (CLI/TUI kodu yok)
#   cli          etiket "noui"   sunucu + komut satırı/TUI (tarayıcı arayüzü gömülü değil)
#   desktop-cli  etiket yok      ikisi birden (önerilen)
#
# Kullanım:
#   ./scripts/package.sh              # sürümü VERSION dosyasından okur
#   ./scripts/package.sh 0.2.0        # belirtilen sürümle derler
#
# Çıktı: dist/   (<e> = desktop | cli | desktop-cli)
#   tekno-llm-router-<v>-<e>-windows-amd64.zip    (portable uygulama, kurulum gerekmez)
#   tekno-llm-router-<v>-<e>-windows-arm64.zip
#   tekno-llm-router-<v>-<e>-linux-amd64.tar.gz   (portable uygulama + kurulum betiği)
#   tekno-llm-router-<v>-<e>-linux-arm64.tar.gz
#   tekno-llm-router-<v>-<e>-darwin-amd64.tar.gz
#   tekno-llm-router-<v>-<e>-darwin-arm64.tar.gz
#   tekno-llm-router-<v>-<e>-all-platforms.zip    (o sürümün altı arşivi + README + CHANGELOG)
#   tekno-llm-router-<v>-source.tar.gz            (kaynak; sürümden bağımsız, tek)
#   SHA256SUMS.txt                                (hepsinin özeti)
# Arşivin üst klasörü de aynı adı taşır (Windows'ta içte TeknoLLMRouter uygulama klasörü).
# Başlatıcılar sürüme göre değişir: desktop = sunucu + tarayıcı; cli = sunucu (çalışmıyorsa)
# + aynı terminalde TUI, tarayıcı açılmaz; desktop-cli = tarayıcı başlatıcıları + ek
# "Terminal" başlatıcısı. Yardımcı ikililer (llm-router-connect, claude-bridge) sürümden
# bağımsız, platform başına bir kez derlenir.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

if [ $# -ge 1 ]; then
  VERSION="$1"
else
  VERSION=$(cat VERSION 2>/dev/null || echo 0.1.0)
fi
NAME="tekno-llm-router"
BUILD="dist/build"
STAGE="dist/stage"
LDFLAGS="-s -w -X main.Version=$VERSION"

echo "==> Tekno LLM Router $VERSION paketleniyor"
python3 scripts/make-icon.py >/dev/null

rm -rf "$BUILD" "$STAGE"
mkdir -p "$BUILD" "$STAGE"

EDITIONS="desktop cli desktop-cli"
PLATFORMS="windows-amd64 windows-arm64 linux-amd64 linux-arm64 darwin-amd64 darwin-arm64"

# edition_tags: sürümün Go build etiketleri (desktop-cli: etiketsiz = varsayılan derleme)
edition_tags() { # <edition>
  case "$1" in
    desktop) echo "nocli" ;;
    cli) echo "noui" ;;
    desktop-cli) echo "" ;;
    *) echo "bilinmeyen sürüm: $1" >&2; exit 1 ;;
  esac
}

build() { # <os> <arch> <fmt>
  os=$1; arch=$2; fmt=$3
  out="$BUILD/$os-$arch"
  mkdir -p "$out"
  for ed in $EDITIONS; do
    mkdir -p "$out/$ed"
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -tags "$(edition_tags "$ed")" \
      -ldflags "$LDFLAGS" -o "$out/$ed/llm-router$fmt" ./cmd/llm-router
  done
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/llm-router-connect$fmt" ./cmd/llm-router-connect
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "$out/claude-bridge$fmt" ./cmd/claude-bridge
  # Windows: pencere açmayan (GUI alt sistemli) başlatıcı; .bat yerine çift tıklanır.
  if [ "$os" = windows ]; then
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -H windowsgui" \
      -o "$out/llm-router-launch.exe" ./cmd/llm-router-launch
  fi
}

echo "==> Derleniyor (windows/linux amd64+arm64, darwin amd64+arm64; sürümler: $EDITIONS)"
build windows amd64 .exe
build windows arm64 .exe
build linux amd64 ""
build linux arm64 ""
build darwin amd64 ""
build darwin arm64 ""

# ---------------------------------------------------------------- Windows
# win_tui_bat: sunucuyu (çalışmıyorsa) gizli başlatıp aynı konsolda TUI açan .bat (yalnız ASCII).
# $2 = başlatıcı exe adı. Başlatıcı pencere alt sistemli olduğundan cmd onu beklemez:
# "start /wait" şart. Etiket/goto kullanılmaz (LF satır sonlu .bat dosyalarında etiketler sorun çıkarabilir).
win_tui_bat() { # <dosya> <baslatici.exe>
  { cat <<'BAT'
@echo off
title Tekno LLM Router
cd /d "%~dp0"
BAT
    printf 'start "" /wait "%%~dp0%s" --no-browser\n' "$2"
    cat <<'BAT'
llm-router.exe tui
echo.
echo Metin arayuzu kapandi. Yonlendirici arka planda calismaya devam ediyor.
echo   Arayuzu yeniden acmak icin : bu dosyaya tekrar cift tiklayin (ya da: llm-router.exe tui)
echo   Durdurmak icin             : Durdur.bat
echo.
pause
BAT
  } > "$1"
}

stage_windows() { # <arch> <edition>
  arch=$1; ed=$2
  dir="$STAGE/$NAME-$VERSION-$ed-windows-$arch"
  app="$dir/TeknoLLMRouter"
  mkdir -p "$app/data" "$app/docs"
  cp "$BUILD/windows-$arch/$ed/llm-router.exe" "$app/llm-router.exe"
  cp "$BUILD/windows-$arch/llm-router-connect.exe" "$app/llm-router-connect.exe"
  cp "$BUILD/windows-$arch/claude-bridge.exe" "$app/claude-bridge.exe"
  cp packaging/icons/icon.ico "$app/icon.ico"
  case "$ed" in
    desktop|desktop-cli)
      # Pencere acmaz: sunucuyu gizli baslatir, tarayiciyi acar (gunluk: data\llm-router.log).
      cp "$BUILD/windows-$arch/llm-router-launch.exe" "$app/Tekno LLM Router.exe"
      # Parola sifirlama: sunucu calisirken de calisir (ayni veritabani; acik oturumlari kapatir).
      cat > "$app/Yonetim parolasini sifirla.bat" <<'BAT'
@echo off
title Tekno LLM Router - Yonetim parolasini sifirla
cd /d "%~dp0"
echo Yonetim parolasi sifirlanir; yeni parolayi asagida girin (en az 6 karakter; acik oturumlar kapanir).
echo.
llm-router.exe --reset-admin
echo.
pause
BAT
      ;;
  esac
  case "$ed" in
    cli)
      cp "$BUILD/windows-$arch/llm-router-launch.exe" "$app/llm-router-launch.exe"
      win_tui_bat "$app/Tekno LLM Router.bat" llm-router-launch.exe ;;
    desktop-cli) win_tui_bat "$app/Tekno LLM Router Terminal.bat" "Tekno LLM Router.exe" ;;
  esac
  cat > "$app/Durdur.bat" <<'BAT'
@echo off
title Tekno LLM Router - Durdur
taskkill /IM llm-router.exe /F >nul 2>&1
taskkill /IM claude-bridge.exe /F >nul 2>&1
echo Durduruldu.
timeout /t 2 >nul
BAT
  cp "packaging/OKU-BENI.$ed.txt" "$app/OKU-BENI.txt"
  echo "$ed" > "$app/EDITION"
  cp README.md CHANGELOG.md "$app/"
  cp docs/PRICES.md docs/SECURITY.md docs/CLAUDE-CODE.md "$app/docs/" 2>/dev/null || true
  cp "packaging/FIRST-RUN.$ed.txt" "$dir/FIRST-RUN.txt"
  (cd "$STAGE" && zip -qrX "../$NAME-$VERSION-$ed-windows-$arch.zip" "$(basename "$dir")")
  rm -rf "$dir"
}

# ---------------------------------------------------------------- Linux/macOS
# unix_tui_sh: sunucu çalışmıyorsa başlatır, aynı terminalde TUI açar (cli ve
# desktop-cli "Terminal" başlatıcısı). `status` çıkış kodu 3 = sunucuya ulaşılamadı.
unix_tui_sh() { # <dosya>
  cat > "$1" <<'SH'
#!/bin/sh
# Tekno LLM Router — portatif başlatıcı (terminal arayüzü)
# Sunucu çalışmıyorsa başlatır, sonra aynı terminalde tam ekran arayüzü açar.
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
export PATH="$DIR:$PATH"
SERVER_PID=
"$DIR/llm-router" status >/dev/null 2>&1
if [ $? -eq 3 ]; then
  echo "Tekno LLM Router başlatılıyor..."
  # Sunucu çıktısı arayüzü bozmasın diye atılır (bu makinede parola gerekmez).
  "$DIR/llm-router" >/dev/null 2>&1 &
  SERVER_PID=$!
  trap 'kill "$SERVER_PID" 2>/dev/null' INT TERM HUP
  i=0
  while [ $i -lt 10 ]; do
    sleep 1
    "$DIR/llm-router" status >/dev/null 2>&1
    [ $? -ne 3 ] && break
    i=$((i + 1))
  done
fi
"$DIR/llm-router" tui
echo
if [ -n "$SERVER_PID" ]; then
  echo "Metin arayüzü kapandı. Yönlendirici arka planda çalışmaya devam ediyor."
  echo "  Arayüzü yeniden açmak için : bu dosyayı yeniden çalıştırın (ya da: $DIR/llm-router tui)"
  echo "  Durdurmak için             : bu pencerede Ctrl+C (ya da: pkill -x llm-router)"
  echo "  Bu pencereyi kapatırsanız yönlendirici de durur."
  wait "$SERVER_PID"
else
  echo "Metin arayüzü kapandı. Yönlendirici zaten çalışıyordu; ona dokunulmadı."
  echo "  Arayüzü yeniden açmak için : bu dosyayı yeniden çalıştırın (ya da: $DIR/llm-router tui)"
fi
SH
  chmod 755 "$1"
}

# unix_reset_sh: yönetim parolasını sıfırlar (desktop ve desktop-cli). Sunucu çalışırken de
# çalışır (aynı SQLite veritabanı; açık yönetim oturumlarını kapatır). Çift tıklanan terminal
# kapanmasın diye sonunda Enter beklenir.
unix_reset_sh() { # <dosya>
  cat > "$1" <<'SH'
#!/bin/sh
# Tekno LLM Router — yönetim parolasını sıfırla
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
echo "Yönetim parolası sıfırlanıyor; yeni parolayı aşağıda girin (en az 6 karakter; açık oturumlar kapanır)."
echo
"$DIR/llm-router" --reset-admin
echo
printf 'Kapatmak için Enter tuşuna basın... '
read -r _
SH
  chmod 755 "$1"
}

stage_unix() { # <os> <arch> <edition>
  os=$1; arch=$2; ed=$3
  label="$ed-$os-$arch"
  dir="$STAGE/$NAME-$VERSION-$label"
  mkdir -p "$dir/data" "$dir/docs" "$dir/systemd" "$dir/share/icons/hicolor/256x256/apps"
  cp "$BUILD/$os-$arch/$ed/llm-router" "$dir/llm-router"
  cp "$BUILD/$os-$arch/llm-router-connect" "$dir/llm-router-connect"
  cp "$BUILD/$os-$arch/claude-bridge" "$dir/claude-bridge"
  chmod 755 "$dir/llm-router" "$dir/llm-router-connect" "$dir/claude-bridge"
  cp packaging/icons/icon-256.png "$dir/share/icons/hicolor/256x256/apps/tekno-llm-router.png"
  cp packaging/install.sh "$dir/install.sh"
  chmod 755 "$dir/install.sh"
  echo "$ed" > "$dir/EDITION"

  case "$ed" in
    desktop|desktop-cli)
      cat > "$dir/tekno-llm-router.desktop" <<'DESK'
[Desktop Entry]
Type=Application
Name=Tekno LLM Router
Comment=Yerel LLM yönlendirici
Exec=sh -c "llm-router >/dev/null 2>&1 & sleep 1; xdg-open http://127.0.0.1:8788"
Icon=tekno-llm-router
Terminal=false
Categories=Development;Utility;
Keywords=llm;router;api;ai;
DESK
      cat > "$dir/Tekno LLM Router.sh" <<'SH'
#!/bin/sh
# Tekno LLM Router — portatif başlatıcı
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
export PATH="$DIR:$PATH"
"$DIR/llm-router" &
sleep 1
if command -v xdg-open >/dev/null 2>&1; then xdg-open http://127.0.0.1:8788
elif command -v open >/dev/null 2>&1; then open http://127.0.0.1:8788
else echo "Tarayıcıda açın: http://127.0.0.1:8788"; fi
wait
SH
      chmod 755 "$dir/Tekno LLM Router.sh"
      unix_reset_sh "$dir/Tekno LLM Router - Parola sifirla.sh"
      ;;
  esac
  case "$ed" in
    cli)
      # Terminalde açılır (Terminal=true); sunucu çalışmıyorsa başlatılır. TUI kapanınca
      # terminal de kapanır: sunucu SIGHUP almasın diye nohup ile başlatılır. install.sh
      # bu satırdaki llm-router çağrılarını kurulu yola çevirir (bkz. install.sh).
      cat > "$dir/tekno-llm-router.desktop" <<'DESK'
[Desktop Entry]
Type=Application
Name=Tekno LLM Router
Comment=Yerel LLM yönlendirici (terminal arayüzü)
Exec=sh -c "llm-router status >/dev/null 2>&1 || { nohup llm-router >/dev/null 2>&1 & sleep 2; }; exec llm-router tui"
Icon=tekno-llm-router
Terminal=true
Categories=Development;Utility;
Keywords=llm;router;api;ai;
DESK
      unix_tui_sh "$dir/Tekno LLM Router.sh"
      ;;
    desktop-cli) unix_tui_sh "$dir/Tekno LLM Router Terminal.sh" ;;
  esac

  if [ "$os" = "linux" ]; then
    cp packaging/llm-router.service "$dir/systemd/"
    cp packaging/claude-bridge.service "$dir/systemd/" 2>/dev/null || true
  fi

  cp README.md CHANGELOG.md "$dir/"
  cp docs/PRICES.md docs/SECURITY.md docs/CLAUDE-CODE.md "$dir/docs/" 2>/dev/null || true
  cp "packaging/FIRST-RUN.$ed.txt" "$dir/FIRST-RUN.txt"

  tar --owner=0 --group=0 --numeric-owner -C "$STAGE" -czf "dist/$NAME-$VERSION-$label.tar.gz" "$(basename "$dir")"
  rm -rf "$dir"
}

echo "==> Paketler hazırlanıyor"
for ed in $EDITIONS; do
  stage_windows amd64 "$ed"
  stage_windows arm64 "$ed"
  stage_unix linux amd64 "$ed"
  stage_unix linux arm64 "$ed"
  stage_unix darwin amd64 "$ed"
  stage_unix darwin arm64 "$ed"
done

# Kaynak arşivi — KİŞİSEL VERİSİZ (sürümden bağımsız, tek).
# Dağıtım/tünel/snapshot betikleri ve altyapı adresleri kaynak arşivine GİRMEZ.
SRCSTAGE="$STAGE/src"
mkdir -p "$SRCSTAGE/$NAME-$VERSION-source"
git ls-files -z | while IFS= read -r -d '' f; do
  case "$f" in
    scripts/deploy-laptop.sh|scripts/laptop-setup-tunnel.sh|scripts/snapshot.sh|scripts/install-git-hook.sh|docs/DEPLOY-LAPTOP.md) continue ;;
    dist/*|data/*) continue ;;
  esac
  dest="$SRCSTAGE/$NAME-$VERSION-source/$f"
  mkdir -p "$(dirname "$dest")"
  cp "$f" "$dest"
done
tar --owner=0 --group=0 --numeric-owner -C "$SRCSTAGE" -czf "dist/$NAME-$VERSION-source.tar.gz" "$NAME-$VERSION-source" || true
rm -rf "$SRCSTAGE"

# Hepsi bir arada: her sürüm için kendi altı arşivi + README + CHANGELOG
for ed in $EDITIONS; do
  mkdir -p "$STAGE/all-$ed"
  for plat in $PLATFORMS; do
    case "$plat" in
      windows-*) ext=zip ;;
      *) ext=tar.gz ;;
    esac
    cp "dist/$NAME-$VERSION-$ed-$plat.$ext" "$STAGE/all-$ed/"
  done
  cp README.md CHANGELOG.md "$STAGE/all-$ed/" 2>/dev/null || true
  (cd "$STAGE/all-$ed" && zip -qrX "../../$NAME-$VERSION-$ed-all-platforms.zip" .)
done
rm -rf "$STAGE"

# Özetler: bu sürümün bütün arşivleri (sürüm numarası "v" ile "-" birlikte aranır).
(cd dist && sha256sum "$NAME-$VERSION"-*.tar.gz "$NAME-$VERSION"-*.zip > SHA256SUMS.txt)

echo
ls -lh dist/"$NAME-$VERSION"-*.zip dist/"$NAME-$VERSION"-*.tar.gz 2>/dev/null
echo
echo "Sürüm: $VERSION"
echo "Paketler: $ROOT/dist"
