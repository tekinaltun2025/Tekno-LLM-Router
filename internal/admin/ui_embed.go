//go:build !noui

package admin

import "embed"

// Tarayıcı arayüzü ikiliye gömülür ("noui" etiketiyle derlenen CLI sürümü hariç).
//
//go:embed ui/*
var uiFS embed.FS
