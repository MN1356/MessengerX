package api

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"syscall"
	"time"
)

func cpuSeconds() float64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				log.Printf("[API] handler panic %s %s: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
				writeErr(w, http.StatusInternalServerError, fmt.Sprintf("internal panic: %v", v))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type selfTestStep struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Ms     int64  `json:"ms"`
}

func runSelfTestStep(name string, fn func() (string, error)) (res selfTestStep) {
	t0 := time.Now()
	res.Name = name
	defer func() {
		res.Ms = time.Since(t0).Milliseconds()
		if v := recover(); v != nil {
			res.OK = false
			res.Detail = fmt.Sprintf("panic: %v", v)
		}
	}()
	detail, err := fn()
	if err != nil {
		res.Detail = err.Error()
		return
	}
	res.OK = true
	res.Detail = detail
	return
}

func runSelfTest(ctx context.Context) []selfTestStep {
	const host = "graph.facebook.com"
	steps := make([]selfTestStep, 0, 5)

	steps = append(steps, runSelfTestStep("rand", func() (string, error) {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		return "ok", nil
	}))

	steps = append(steps, runSelfTestStep("dns", func() (string, error) {
		sctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupHost(sctx, host)
		if err != nil {
			return "", err
		}
		if len(addrs) == 0 {
			return "", fmt.Errorf("no addresses for %s", host)
		}
		return fmt.Sprintf("%d addr (%s)", len(addrs), addrs[0]), nil
	}))

	steps = append(steps, runSelfTestStep("tcp", func() (string, error) {
		sctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(sctx, "tcp", host+":443")
		if err != nil {
			return "", err
		}
		_ = conn.Close()
		return "connected", nil
	}))

	steps = append(steps, runSelfTestStep("tls", func() (string, error) {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", host+":443", &tls.Config{ServerName: host})
		if err != nil {
			return "", err
		}
		state := conn.ConnectionState()
		_ = conn.Close()
		return fmt.Sprintf("tls 0x%x", state.Version), nil
	}))

	steps = append(steps, runSelfTestStep("https", func() (string, error) {
		sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(sctx, http.MethodHead, "https://"+host+"/", nil)
		if err != nil {
			return "", err
		}
		hc := &http.Client{Timeout: 5 * time.Second}
		resp, err := hc.Do(req)
		if err != nil {
			return "", err
		}
		_ = resp.Body.Close()
		return fmt.Sprintf("HTTP %d", resp.StatusCode), nil
	}))

	return steps
}
