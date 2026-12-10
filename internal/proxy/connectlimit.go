package proxy

import (
	"context"
	"errors"
	"net/http/httptrace"
	"time"
)

// connectLimit, sessiz geçiş modunda bir sağlayıcıya BAĞLANTI (DNS + TCP + TLS)
// kurmak için tanınan süredir. Bağlandıktan sonra yanıtın gecikmesi bu sınırla kesilmez.
var connectLimit = 3 * time.Second

// errConnectTimeout, bağlantı sınırı dolduğunda bağlamın iptal nedenidir.
var errConnectTimeout = errors.New("connect limit exceeded")

// SetConnectLimitForTest bağlantı sınırını değiştirir; dönen işlev eskisini geri yükler.
// Yalnız testlerde (başka paketlerdeki uçtan uca testler dahil) kullanılır.
func SetConnectLimitForTest(d time.Duration) (restore func()) {
	old := connectLimit
	connectLimit = d
	return func() { connectLimit = old }
}

// withConnectLimit, ctx'i bağlantı sınırıyla sarar: sınır dolduğunda hâlâ bağlantı
// alınmadıysa bağlam errConnectTimeout nedeniyle iptal olur. GotConn gelince (havuzdan
// gelen bağlantıda hemen) zamanlayıcı durur. Dönen cancel hem zamanlayıcıyı durdurur
// hem de sarılan bağlamı ve baseCancel'ı iptal eder; stop yalnız zamanlayıcıyı durdurur.
func withConnectLimit(ctx context.Context, baseCancel context.CancelFunc) (context.Context, context.CancelFunc, func()) {
	cctx, ccancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(connectLimit, func() { ccancel(errConnectTimeout) })
	stop := func() { timer.Stop() }
	cctx = httptrace.WithClientTrace(cctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { timer.Stop() },
	})
	cancel := func() {
		timer.Stop()
		ccancel(nil)
		baseCancel()
	}
	return cctx, cancel, stop
}
