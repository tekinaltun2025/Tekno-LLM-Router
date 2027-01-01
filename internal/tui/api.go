// Package tui, Tekno LLM Router'ın tam ekran metin arayüzüdür (`llm-router tui`).
//
// Mimari: Bubble Tea (Elm) modeli. Durum yalnız Update içinde değişir; tüm G/Ç
// (yönetim API'si çağrıları, dosya yazma) tea.Cmd olarak çalışır ve sonucu bir
// ileti olarak geri getirir; View, modelin (ve genişlik/yüksekliğin) saf bir
// işlevidir. Arayüz yönlendiriciyle yalnız API arayüzü üzerinden konuşur
// (*cli.Client onu sağlar), böylece testler sahte bir API ile çalışır.
package tui

import (
	"context"

	"github.com/tekinaltun/llm-router/internal/cli"
)

// API, arayüzün kullandığı yönetim API'si yöntemleridir; *cli.Client'ın alt kümesi.
type API interface {
	Me(ctx context.Context) (cli.Me, error)
	Overview(ctx context.Context) (cli.Overview, error)

	People(ctx context.Context) ([]cli.Person, error)
	CreatePerson(ctx context.Context, name string) (cli.CreatedPerson, error)
	SetPersonEnabled(ctx context.Context, id string, enabled bool) (string, error)
	DeletePerson(ctx context.Context, id string) (string, error)
	ResetPersonKey(ctx context.Context, id string) (string, error)
	RevealPersonKey(ctx context.Context, id string) (string, error)
	MasterKey(ctx context.Context, reset bool) (key, prefix string, err error)

	Providers(ctx context.Context) ([]cli.ProviderView, error)
	SetProviderEnabled(ctx context.Context, id string, enabled bool) error
	SetProviderSubscription(ctx context.Context, id string, on bool) error
	SetProviderBilling(ctx context.Context, id, billing string) error
	SetProviderSessionHeader(ctx context.Context, id, header string) error
	SetProviderAutoAdd(ctx context.Context, id string, on bool) error
	ClearHealth(ctx context.Context, model string) error
	ClearAllHealth(ctx context.Context) error
	SetProviderKey(ctx context.Context, id, key string) (string, error)
	DeleteProviderKey(ctx context.Context, id string) error
	TestProvider(ctx context.Context, id, baseURL string, allowPrivate bool) (cli.TestResult, error)
	DiscoverProvider(ctx context.Context, id string) (cli.DiscoverResult, error)

	Models(ctx context.Context) ([]cli.Model, error)
	SetModelEnabled(ctx context.Context, id string, enabled bool) error
	AddModel(ctx context.Context, providerID, upstreamID, name string) (cli.Model, error)
	HideModel(ctx context.Context, id string) ([]string, error)
	UnhideModel(ctx context.Context, id string) ([]string, error)
	SetModelFree(ctx context.Context, id string, free bool) error
	SetModelContext(ctx context.Context, id string, tokens int64) error
	RemoveModel(ctx context.Context, id string) ([]string, error)

	Routing(ctx context.Context) (cli.RoutingInfo, error)
	PutRouting(ctx context.Context, routing map[string]any) error
	PutDefaultTier(ctx context.Context, tier string) error

	Requests(ctx context.Context, q cli.RequestQuery) ([]cli.RequestRecord, error)
	Request(ctx context.Context, id string) (cli.RequestDetail, error)

	PutSettings(ctx context.Context, patch map[string]any) error
	Sharing(ctx context.Context) (cli.SharingStatus, error)
	SharingOff(ctx context.Context) error
	ChangePassword(ctx context.Context, current, next string) error
	Setup(ctx context.Context, password string) error
	ExportBackup(ctx context.Context) (data []byte, filename string, err error)
	ImportBackup(ctx context.Context, data []byte, mode string) (cli.ImportResult, error)

	Quotas(ctx context.Context, refresh bool) (cli.QuotaReport, error)

	Events(ctx context.Context) (<-chan cli.Event, error)
}

var _ API = (*cli.Client)(nil)
