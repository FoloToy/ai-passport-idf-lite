package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/gateway"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/templates"
)

func main() {
	listenAddr := envOr("LISTEN_ADDR", ":8795")
	region := envOr("REGION", "cn")
	sdkVersion := envOr("SDK_VERSION", protocol.DefaultSDKVersion)
	publicOrigin := os.Getenv("PUBLIC_ORIGIN")
	workerToken := os.Getenv("WORKER_TOKEN")
	artifactDir := envOr("ARTIFACT_DIR", "./data/artifacts")
	casesDir := envOr("CASES_DIR", "../cases")
	appCaseH := envOr("APP_CASE_H", "../codelabs-overlay/main/app_case.h")
	ttlHours := envInt("ARTIFACT_TTL_HOURS", 24)
	leaseSec := envInt("LEASE_TIMEOUT_SEC", 45)
	rateLimit := envInt("RATE_LIMIT_PER_MIN", 60)

	tpls, err := templates.Load(casesDir, appCaseH)
	if err != nil {
		log.Fatalf("load templates: %v", err)
	}
	log.Printf("[gateway] loaded %d templates from %s", len(tpls), casesDir)

	srv, err := gateway.NewServer(gateway.Config{
		Region:          region,
		SDKVersion:      sdkVersion,
		PublicOrigin:    publicOrigin,
		WorkerToken:     workerToken,
		ArtifactDir:     artifactDir,
		ArtifactTTL:     time.Duration(ttlHours) * time.Hour,
		LeaseTimeout:    time.Duration(leaseSec) * time.Second,
		RateLimitPerMin: rateLimit,
		Templates:       tpls,
	})
	if err != nil {
		log.Fatalf("init gateway: %v", err)
	}
	defer srv.Close()

	httpSrv := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go func() {
		log.Printf("[gateway] listening on %s (region=%s, public_origin=%q)", listenAddr, region, publicOrigin)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("[gateway] shutting down gracefully...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}
