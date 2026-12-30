package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"messenger-bb10/backend/internal/api"
	"messenger-bb10/backend/internal/client"
	"messenger-bb10/backend/internal/logbuf"
	"messenger-bb10/backend/internal/store"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "loopback listen address")
	dataDir := flag.String("data", "./data", "directory for persisted session state")
	flag.Parse()

	lines := 120
	if client.SyncTraceEnabled() {
		lines = 1200
	}
	logs := logbuf.New(lines)
	mw := zerolog.MultiLevelWriter(os.Stderr, logs)
	logger := zerolog.New(mw).With().Timestamp().Logger().Level(zerolog.InfoLevel)
	installBB10DNSFallback(logger)
	if tr, ok := http.DefaultTransport.(*http.Transport); ok && tr != nil {
		dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, err := net.SplitHostPort(addr); err == nil && host == "::1" {
				return dialer.DialContext(ctx, network, addr)
			}
			return dialer.DialContext(ctx, "tcp4", addr)
		}
	}

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		logger.Fatal().Err(err).Msg("Failed to create data directory")
	}
	lockPath := filepath.Join(*dataDir, "daemon.lock")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to open daemon lock file")
	}
	defer lockFile.Close()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			logger.Info().Msg("Another messenger-daemon instance holds daemon.lock, exiting")
			return
		}
		logger.Warn().Err(err).Msg("Failed to acquire daemon.lock, continuing with port check")
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		if strings.Contains(err.Error(), "address already in use") {
			logger.Info().Str("addr", *addr).Msg("Another messenger-daemon instance is already listening, exiting")
			return
		}
		logger.Fatal().Err(err).Str("addr", *addr).Msg("Failed to bind HTTP listen address")
	}

	apiToken, err := loadOrCreateAPIToken(*dataDir)
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to initialize local API auth token")
	}
	st := store.New(*dataDir)
	mgr := client.NewManager(st, logger, logs)

	savedState, err := mgr.LoadSavedSync()
	if err != nil {
		logger.Warn().Err(err).Msg("Failed to load saved session on startup")
	}
	startupCtx, startupCancel := context.WithCancel(context.Background())
	if client.SyncTraceEnabled() {
		go mgr.RunSyncTrace(startupCtx)
	}
	if savedState != nil {
		go func(ctx context.Context) {
			backoff := 5 * time.Second
			for mgr.NeedsSavedConnect() {
				attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := mgr.ConnectSaved(attemptCtx, savedState)
				cancel()
				if err == nil || !mgr.NeedsSavedConnect() || ctx.Err() != nil {
					if err != nil && ctx.Err() == nil {
						logger.Warn().Err(err).Msg("Failed to connect saved session on startup")
					}
					return
				}
				logger.Warn().Err(err).Dur("retry_in", backoff).Msg("Failed to connect saved session on startup, retrying")
				timer := time.NewTimer(backoff)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				if backoff < 30*time.Second {
					backoff *= 2
					if backoff > 30*time.Second {
						backoff = 30 * time.Second
					}
				}
			}
		}(startupCtx)
	}

	go func(ctx context.Context) {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			mgr.PrewarmCacheStats()
		}
	}(startupCtx)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.NewHandlerWithToken(mgr, apiToken),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info().Str("addr", *addr).Msg("messenger-daemon listening")
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigCh:
		logger.Info().Msg("Shutting down")
	case err := <-errCh:
		if err != nil {
			logger.Fatal().Err(err).Msg("HTTP server failed")
		}
	}

	startupCancel()
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
	mgr.Close()
}

func readValidAPIToken(tokenPath string) string {
	raw, err := os.ReadFile(tokenPath)
	if err != nil {
		return ""
	}
	tok := strings.TrimSpace(string(raw))
	if len(tok) < 32 {
		return ""
	}
	_ = os.Chmod(tokenPath, 0o600)
	return tok
}

func loadOrCreateAPIToken(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("mkdir data dir: %w", err)
	}
	tokenPath := filepath.Join(dataDir, "api.token")
	if tok := readValidAPIToken(tokenPath); tok != "" {
		return tok, nil
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate api token: %w", err)
	}
	tok := hex.EncodeToString(buf)

	f, err := os.OpenFile(tokenPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, writeErr := f.Write([]byte(tok + "\n"))
		chmodErr := f.Chmod(0o600)
		closeErr := f.Close()
		if writeErr != nil {
			_ = os.Remove(tokenPath)
			return "", fmt.Errorf("write token: %w", writeErr)
		}
		if chmodErr != nil {
			_ = os.Remove(tokenPath)
			return "", fmt.Errorf("chmod token: %w", chmodErr)
		}
		if closeErr != nil {
			_ = os.Remove(tokenPath)
			return "", fmt.Errorf("close token: %w", closeErr)
		}
		return tok, nil
	}
	if errors.Is(err, os.ErrExist) {
		for i := 0; i < 15; i++ {
			if existing := readValidAPIToken(tokenPath); existing != "" {
				return existing, nil
			}
			time.Sleep(20 * time.Millisecond)
		}
		tmpFile, tmpErr := os.CreateTemp(dataDir, "api.token.*.tmp")
		if tmpErr != nil {
			return "", fmt.Errorf("create temp token: %w", tmpErr)
		}
		tmpName := tmpFile.Name()
		_, wErr := tmpFile.Write([]byte(tok + "\n"))
		chErr := tmpFile.Chmod(0o600)
		clErr := tmpFile.Close()
		if wErr != nil || chErr != nil || clErr != nil {
			_ = os.Remove(tmpName)
			return "", fmt.Errorf("write temp token: %v %v %v", wErr, chErr, clErr)
		}
		if renErr := os.Rename(tmpName, tokenPath); renErr != nil {
			_ = os.Remove(tmpName)
			if existing := readValidAPIToken(tokenPath); existing != "" {
				return existing, nil
			}
			return "", fmt.Errorf("rename token: %w", renErr)
		}
		return tok, nil
	}
	return "", fmt.Errorf("open token: %w", err)
}
