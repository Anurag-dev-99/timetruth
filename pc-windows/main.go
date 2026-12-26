package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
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
		log.Printf("[warning] UDP auto-discovery unavailable on :%d (%v) — you can still type the IP manually in Android", cfg.DiscoveryPort, err)
	} else {
		defer udpConn.Close()
	}

	httpSrv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	printStartupBanner(cfg, dataDir)

	if !*noBrowserFlag {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openBrowserURL(fmt.Sprintf("http://127.0.0.1:%d", cfg.Port))
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Println("Shutting down TimeTruth and saving tracking data...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		_ = store.Flush()
	case err := <-errCh:
		log.Fatalf("Server failed: %v", err)
	}
}

func printStartupBanner(cfg Config, dataDir string) {
	ips := ListLANIPs()
	primaryIP := "<your-pc-wifi-ip>"
	if len(ips) > 0 {
		primaryIP = ips[0]
	}

	fmt.Println("============================================================")
	fmt.Println("  TimeTruth — Real-Time PC + Android Time-Burn Tracker")
	fmt.Println("============================================================")
	fmt.Printf("  Live Dashboard : http://127.0.0.1:%d\n", cfg.Port)
	fmt.Printf("  Wi-Fi Address  : %s:%d\n", primaryIP, cfg.Port)
	if len(ips) > 1 {
		fmt.Printf("  Other LAN IPs  : %s\n", strings.Join(ips[1:], ", "))
	}
	fmt.Printf("  Pairing PIN    : %s\n", cfg.Pin)
	fmt.Printf("  UDP Discovery  : :%d\n", cfg.DiscoveryPort)
	fmt.Printf("  Data Directory : %s\n", dataDir)
	fmt.Println("------------------------------------------------------------")
	fmt.Println("  Tip: Load the 'edge-extension' folder in edge://extensions")
	fmt.Println("       for exact YouTube Shorts vs regular YouTube tracking.")
	fmt.Println("  Press Ctrl+C to stop cleanly.")
	fmt.Println("============================================================")
}
