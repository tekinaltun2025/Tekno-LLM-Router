//go:build noui

package admin

import "embed"

// CLI sürümü: ui/ gömülmez; boş dosya sistemi her varlık için "yok" döner (404).
var uiFS embed.FS
