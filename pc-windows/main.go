package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func main() {
	portFlag := flag.Int("port", 0, "HTTP port for dashboard & mobile Wi-Fi sync (default 9867)")
	udpFlag := flag.Int("discovery-port", 0, "UDP port for LAN auto-discovery (default 9868)")
	pinFlag := flag.String("pin", "", "Custom 6-digit pairing PIN (default: auto-generated & saved)")
	dataDirFlag := flag.String("data-dir", "", "Custom directory for config and daily tracking logs")
	noBrowserFlag := flag.Bool("no-browser", false, "Do not auto-open the dashboard in your default browser")
	flag.Parse()

	dataDir := strings.TrimSpace(*dataDirFlag)
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}

	cfgMgr, err := NewConfigManager(dataDir, *portFlag, strings.TrimSpace(*pinFlag))
	if err != nil {
		log.Fatalf("Failed to initialize config: %v", err)
	}
	cfg := cfgMgr.Get()
	if *udpFlag > 0 {
		cfg.DiscoveryPort = *udpFlag
	}

	// Single-instance check on Windows: if already running, simply open dashboard in browser and exit cleanly.
	releaseLock, isPrimary := AcquireSingleInstance()
	if !isPrimary {
		openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", cfg.Port))
		return
	}
	defer releaseLock()

	// When compiled with -H=windowsgui, route logs cleanly to %APPDATA%\TimeTruth\timetruth.log
	if runtime.GOOS == "windows" {
		if f, err := openRotatingLog(filepath.Join(dataDir, "timetruth.log")); err == nil {
			defer f.Close()
			log.SetOutput(f)
		}
	}

	store, err := NewStore(dataDir)
	if err != nil {
		log.Fatalf("Failed to initialize data store: %v", err)
	}

	coordinator := NewTrackerCoordinator(store, cfgMgr)
	srv := NewServer(store, cfgMgr, coordinator, dataDir)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Start PC foreground tracker loop
	go coordinator.StartPCLoop(ctx)

	// Start UDP LAN auto-discovery responder for Android
	udpConn, err := StartDiscoveryResponder(ctx, cfg.Port, cfg.DiscoveryPort)
	if err != nil {
		log.Printf("[warning] UDP auto-discovery unavailable on :%d (%v)", cfg.DiscoveryPort, err)
	} else {
		defer udpConn.Close()
	}

	httpSrv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	logStartupInfo(cfg, dataDir)

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	if !*noBrowserFlag {
		go func() {
			time.Sleep(500 * time.Millisecond)
			openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", cfg.Port))
		}()
	}

	go func() {
		if err := <-errCh; err != nil {
			log.Printf("HTTP server failed: %v", err)
			stop()
		}
	}()

	// Runs the native Windows System Tray + Floating Burn Pill message loop (blocks until Exit or Ctrl+C).
	RunDesktopUI(ctx, cfgMgr, coordinator, dataDir, func() {
		stop()
	})

	log.Println("Shutting down TimeTruth and saving tracking data...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = store.Flush()
}

func openRotatingLog(path string) (*os.File, error) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(path, path+".old")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

func logStartupInfo(cfg Config, dataDir string) {
	ips := ListLANIPs()
	primaryIP := "<your-pc-wifi-ip>"
	if len(ips) > 0 {
		primaryIP = ips[0]
	}
	log.Printf("TimeTruth v2.0 started — Dashboard: http://127.0.0.1:%d | Wi-Fi: %s:%d | PIN: %s | Data: %s",
		cfg.Port, primaryIP, cfg.Port, cfg.Pin, dataDir)
}
