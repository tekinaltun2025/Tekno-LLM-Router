//go:build nocli && noui

package edition

// "nocli" ve "noui" birlikte kullanılamaz: ikisi birden hiçbir arayüzü olmayan
// bir ikili üretirdi. Aşağıdaki tanımsız ad, derleme hatasında görünür.
var _ = HATA_nocli_ve_noui_etiketleri_birlikte_kullanilamaz
