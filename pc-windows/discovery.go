package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"os"
	"sort"
	"strings"
)

const (
	DiscoveryRequest = "TIMETRUTH_DISCOVER_V1"
)

type DiscoveryResponse struct {
	App     string `json:"app"`
	Version int    `json:"version"`
	Name    string `json:"name"`
	Port    int    `json:"port"`
}

// StartDiscoveryResponder listens on UDP :9868 and replies to TimeTruth Android LAN discovery probes.
func StartDiscoveryResponder(ctx context.Context, httpPort int, udpPort int) (*net.UDPConn, error) {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: udpPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return nil, err
	}

	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "Windows-PC"
	}

	respBytes, _ := json.Marshal(DiscoveryResponse{
		App:     "timetruth",
		Version: 1,
		Name:    hostname,
		Port:    httpPort,
	})

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	go func() {
		buf := make([]byte, 1024)
		for {
			n, remoteAddr, err := conn.ReadFromUDP(buf)
			if err != nil {
				select {
				case <-ctx.Done():
					return
				default:
					continue
				}
			}
			msg := strings.TrimSpace(string(buf[:n]))
			if msg == DiscoveryRequest {
				if _, err := conn.WriteToUDP(respBytes, remoteAddr); err != nil {
					log.Printf("[discovery] reply to %s failed: %v", remoteAddr, err)
				}
			}
		}
	}()

	return conn, nil
}

// ListLANIPs returns private IPv4 addresses sorted with Wi-Fi / LAN adapters first.
func ListLANIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	type candidate struct {
		ip       string
		priority int
	}
	var results []candidate

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLower := strings.ToLower(iface.Name)
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}

			prio := 50
			if strings.Contains(nameLower, "wi-fi") || strings.Contains(nameLower, "wifi") || strings.Contains(nameLower, "wlan") {
				prio = 10
			} else if strings.Contains(nameLower, "ethernet") || strings.HasPrefix(nameLower, "eth") || strings.HasPrefix(nameLower, "en") {
				prio = 20
			} else if strings.Contains(nameLower, "vethernet") || strings.Contains(nameLower, "wsl") ||
				strings.Contains(nameLower, "docker") || strings.Contains(nameLower, "vmware") ||
				strings.Contains(nameLower, "virtualbox") || strings.Contains(nameLower, "tailscale") ||
				strings.Contains(nameLower, "zerotier") {
				prio = 90
			}

			results = append(results, candidate{ip: ip4.String(), priority: prio})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].priority != results[j].priority {
			return results[i].priority < results[j].priority
		}
		return results[i].ip < results[j].ip
	})

	ips := make([]string, 0, len(results))
	for _, r := range results {
		ips = append(ips, r.ip)
	}
	return ips
}
