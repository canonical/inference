package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/canonical/inference/internal/snapcatalog"
)

func TestShareProvidersPath(t *testing.T) {
	t.Run("override", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "/override/providers")
		t.Setenv("SNAP", "/snap/inference/current")
		if got := shareProvidersPath(); got != "/override/providers" {
			t.Fatalf("got %q, want override path", got)
		}
	})

	t.Run("snap default", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "")
		t.Setenv("SNAP", "/snap/inference/current")
		want := filepath.Join("/snap/inference/current", "share/providers")
		if got := shareProvidersPath(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("not configured", func(t *testing.T) {
		t.Setenv(sharedProvidersPathEnvVar, "")
		t.Setenv("SNAP", "")
		if got := shareProvidersPath(); got != "" {
			t.Fatalf("got %q, want empty path", got)
		}
	})
}

func TestListenAddress(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		port    int
		want    string
		wantErr bool
	}{
		{name: "defaults", host: defaultHost, port: defaultPort, want: "127.0.0.1:8400"},
		{name: "configured", host: "::1", port: 9000, want: "[::1]:9000"},
		{name: "empty host", port: 9000, wantErr: true},
		{name: "port too low", host: "127.0.0.1", port: 0, wantErr: true},
		{name: "port too high", host: "127.0.0.1", port: 65536, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := listenAddress(tt.host, tt.port)
			if (err != nil) != tt.wantErr {
				t.Fatalf("listenAddress() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("listenAddress() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestServerOptionsFromEnvironment(t *testing.T) {
	tests := []struct {
		name             string
		host             string
		port             string
		logLevel         string
		enableTimestamps string
		want             serverOptions
		wantErr          bool
		corsOrigins      string
		storageFile      string
		missingStorage   bool
		wantErrMessage   string
		auth             string
		apiKeyPath       string
	}{
		{
			name: "defaults",
			want: serverOptions{host: defaultHost, port: defaultPort, logLevel: slog.LevelInfo, logTimestamps: false},
		},
		{
			name:             "configured",
			host:             "0.0.0.0",
			port:             "9000",
			logLevel:         "DEBUG",
			enableTimestamps: "true",
			want:             serverOptions{host: "0.0.0.0", port: 9000, logLevel: slog.LevelDebug, logTimestamps: true},
		},
		{
			name:    "invalid port",
			port:    "invalid",
			wantErr: true,
		},
		{
			name:     "invalid log level",
			logLevel: "invalid",
			wantErr:  true,
		},
		{
			name:     "log level warn",
			logLevel: "WARN",
			want:     serverOptions{host: defaultHost, port: defaultPort, logLevel: slog.LevelWarn, logTimestamps: false},
		},
		{
			name:             "timestamps enabled",
			enableTimestamps: "true",
			want:             serverOptions{host: defaultHost, port: defaultPort, logLevel: slog.LevelInfo, logTimestamps: true},
		},
		{
			name:             "timestamps disabled",
			enableTimestamps: "false",
			want:             serverOptions{host: defaultHost, port: defaultPort, logLevel: slog.LevelInfo, logTimestamps: false},
		},
		{name: "storage file", storageFile: "/custom/storage.json", want: serverOptions{host: defaultHost, port: defaultPort, storagePath: "/custom/storage.json"}},
		{name: "storage file expanded", storageFile: "$SNAP_DATA/custom.json", want: serverOptions{host: defaultHost, port: defaultPort, storagePath: "/snap/data/custom.json"}},
		{name: "storage file missing", missingStorage: true, wantErr: true, wantErrMessage: "INFERENCE_STORAGE_FILE must be set"},
		{name: "storage file empty after expansion", storageFile: "$UNSET_STORAGE_PATH", wantErr: true, wantErrMessage: "INFERENCE_STORAGE_FILE must be set"},
		{name: "CORS origins empty", corsOrigins: " , ", want: serverOptions{host: defaultHost, port: defaultPort}},
		{name: "CORS origins", corsOrigins: "https://a.example, *.b.example ,", want: serverOptions{host: defaultHost, port: defaultPort, corsOrigins: []string{"https://a.example", "*.b.example"}}},
		{name: "auth disabled", auth: "false", want: serverOptions{host: defaultHost, port: defaultPort}},
		{name: "auth enabled", auth: "true", apiKeyPath: "/var/lib/inference/api-key.txt", want: serverOptions{host: defaultHost, port: defaultPort, authRequired: true, apiKeyPath: "/var/lib/inference/api-key.txt"}},
		{name: "auth enabled without API key path", auth: "true", wantErr: true},
		{name: "invalid auth option", auth: "1", wantErr: true},
		{name: "API key path override", apiKeyPath: "/override/api-key.txt", want: serverOptions{host: defaultHost, port: defaultPort, logLevel: slog.LevelInfo, apiKeyPath: "/override/api-key.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SNAP_DATA", "/snap/data")
			t.Setenv("UNSET_STORAGE_PATH", "")
			if tt.storageFile == "" && !tt.missingStorage {
				tt.storageFile = "/snap/data/storage.json"
			}
			t.Setenv(storageFileEnvVar, tt.storageFile)
			if !tt.wantErr && tt.want.storagePath == "" {
				tt.want.storagePath = "/snap/data/storage.json"
			}
			t.Setenv(httpHostEnvVar, tt.host)
			t.Setenv(httpPortEnvVar, tt.port)
			t.Setenv(logLevelEnvVar, tt.logLevel)
			t.Setenv(enableTimestampsEnvVar, tt.enableTimestamps)
			t.Setenv(httpCORSOriginsEnvVar, tt.corsOrigins)
			t.Setenv(httpAuthEnvVar, tt.auth)
			t.Setenv(apiKeyPathEnvVar, tt.apiKeyPath)
			got, err := serverOptionsFromEnvironment()
			if (err != nil) != tt.wantErr {
				t.Fatalf("serverOptionsFromEnvironment() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErrMessage != "" && (err == nil || err.Error() != tt.wantErrMessage) {
				t.Fatalf("got error %v, want %q", err, tt.wantErrMessage)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("serverOptionsFromEnvironment() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpstreamClientAllowsSlowInferenceHeaders(t *testing.T) {
	client := newUpstreamClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport type = %T", client.Transport)
	}
	if transport.ResponseHeaderTimeout != 0 {
		t.Errorf("response header timeout = %v, want no timeout", transport.ResponseHeaderTimeout)
	}
	if transport.MaxResponseHeaderBytes != maxResponseHeaderBytes {
		t.Errorf("maximum response header bytes = %d, want %d", transport.MaxResponseHeaderBytes, maxResponseHeaderBytes)
	}
}

func TestCatalogClientHasTimeout(t *testing.T) {
	if got := newCatalogClient().Timeout; got != catalogRequestTimeout {
		t.Fatalf("timeout=%v, want %v", got, catalogRequestTimeout)
	}
}

func TestRefreshCatalogLogsConfigurationError(t *testing.T) {
	t.Setenv(snapcatalog.EnvVar, "")
	t.Setenv("SNAP_COMMON", "")
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))

	refreshCatalog(context.Background(), logger)

	if got := output.String(); !strings.Contains(got, snapcatalog.ErrNotConfigured.Error()) {
		t.Fatalf("log output = %q, want catalog configuration error", got)
	}
}

func TestRefreshCatalogPeriodicallyRefreshesBeforeStopping(t *testing.T) {
	t.Setenv(snapcatalog.EnvVar, "")
	t.Setenv("SNAP_COMMON", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var output bytes.Buffer
	done := make(chan struct{})
	logger := slog.New(slog.NewTextHandler(&output, nil))
	go func() {
		refreshCatalogPeriodically(ctx, time.Hour, logger)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("periodic refresh did not stop after cancellation")
	}
	if got := output.String(); !strings.Contains(got, "refreshing snap catalog") {
		t.Fatalf("log output = %q, want initial catalog refresh", got)
	}
}

func TestShutdownServerDrainsInflightRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	serverContext, cancelRequests := context.WithCancelCause(context.Background())
	defer cancelRequests(nil)

	testServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	}))
	testServer.Config.BaseContext = func(net.Listener) context.Context {
		return serverContext
	}
	testServer.Start()
	defer testServer.Close()

	requestDone := make(chan error, 1)
	go func() {
		response, err := testServer.Client().Get(testServer.URL)
		if err == nil {
			_, err = io.ReadAll(response.Body)
			_ = response.Body.Close()
		}
		requestDone <- err
	}()
	<-started

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- shutdownServer(testServer.Config, cancelRequests, nil, time.Second)
	}()
	select {
	case err := <-shutdownDone:
		t.Fatalf("shutdown returned before request drained: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(release)
	if err := <-shutdownDone; err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}
	if err := <-requestDone; err != nil {
		t.Fatalf("in-flight request failed: %v", err)
	}
}

func TestShutdownServerCancelsRequestAtDeadline(t *testing.T) {
	started := make(chan struct{})
	requestCause := make(chan error, 1)
	serverContext, cancelRequests := context.WithCancelCause(context.Background())
	defer cancelRequests(nil)

	testServer := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		requestCause <- context.Cause(r.Context())
	}))
	testServer.Config.BaseContext = func(net.Listener) context.Context {
		return serverContext
	}
	testServer.Start()
	defer testServer.Close()

	requestDone := make(chan struct{})
	go func() {
		response, err := testServer.Client().Get(testServer.URL)
		if err == nil {
			_ = response.Body.Close()
		}
		close(requestDone)
	}()
	<-started

	err := shutdownServer(testServer.Config, cancelRequests, nil, 20*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown error = %v, want deadline exceeded", err)
	}
	if cause := <-requestCause; !errors.Is(cause, http.ErrServerClosed) {
		t.Fatalf("request cancellation cause = %v, want server closed", cause)
	}
	select {
	case <-requestDone:
	case <-time.After(time.Second):
		t.Fatal("client request did not finish after forced shutdown")
	}
}

func TestHijackedConnectionsCloseDuringShutdown(t *testing.T) {
	tracker := newHijackedConnections()
	serverConnection, clientConnection := net.Pipe()
	defer clientConnection.Close()

	tracker.connState(serverConnection, http.StateHijacked)
	tracker.close()

	if _, err := clientConnection.Write([]byte("probe")); err == nil {
		t.Fatal("hijacked connection remained open")
	}

	lateServerConnection, lateClientConnection := net.Pipe()
	defer lateClientConnection.Close()
	tracker.connState(lateServerConnection, http.StateHijacked)
	if _, err := lateClientConnection.Write([]byte("probe")); err == nil {
		t.Fatal("connection hijacked during shutdown remained open")
	}
}

func TestNewLogHandlerWithoutTimestamps(t *testing.T) {
	var buf bytes.Buffer
	handler := newLogHandler(&buf, slog.LevelInfo, false)
	logger := slog.New(handler)

	logger.Info("test message", "key", "value")
	output := buf.String()

	if strings.Contains(output, "time=") {
		t.Errorf("expected no timestamp in output, got: %s", output)
	}
	if !strings.Contains(output, "msg=\"test message\"") {
		t.Errorf("expected message in output, got: %s", output)
	}
	if !strings.Contains(output, "key=value") {
		t.Errorf("expected key-value pair in output, got: %s", output)
	}
}

func TestNewLogHandlerWithTimestamps(t *testing.T) {
	var buf bytes.Buffer
	handler := newLogHandler(&buf, slog.LevelInfo, true)
	logger := slog.New(handler)

	logger.Info("test message", "key", "value")
	output := buf.String()

	if !strings.Contains(output, "time=") {
		t.Errorf("expected timestamp in output, got: %s", output)
	}
	if !strings.Contains(output, "msg=\"test message\"") {
		t.Errorf("expected message in output, got: %s", output)
	}
	if !strings.Contains(output, "key=value") {
		t.Errorf("expected key-value pair in output, got: %s", output)
	}
}

func TestNewLogHandlerRespectLogLevel(t *testing.T) {
	tests := []struct {
		name    string
		level   slog.Level
		logFunc func(*slog.Logger)
		wantLog bool
	}{
		{
			name:    "info level logs info",
			level:   slog.LevelInfo,
			logFunc: func(logger *slog.Logger) { logger.Info("info message") },
			wantLog: true,
		},
		{
			name:    "warn level ignores info",
			level:   slog.LevelWarn,
			logFunc: func(logger *slog.Logger) { logger.Info("info message") },
			wantLog: false,
		},
		{
			name:    "warn level logs warn",
			level:   slog.LevelWarn,
			logFunc: func(logger *slog.Logger) { logger.Warn("warn message") },
			wantLog: true,
		},
		{
			name:    "debug level logs everything",
			level:   slog.LevelDebug,
			logFunc: func(logger *slog.Logger) { logger.Debug("debug message") },
			wantLog: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			handler := newLogHandler(&buf, tt.level, false)
			logger := slog.New(handler)

			tt.logFunc(logger)

			output := buf.String()
			hasContent := len(strings.TrimSpace(output)) > 0

			if tt.wantLog && !hasContent {
				t.Errorf("expected log output, got: %q", output)
			}
			if !tt.wantLog && hasContent {
				t.Errorf("did not expect log output, got: %q", output)
			}
		})
	}
}
