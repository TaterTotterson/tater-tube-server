//go:build linux

package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

var discoveryInterfaceName = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,15}$`)

type discoveryLink struct {
	name string
	ip   netip.Addr
}

func discoveryLAN(requested string) discoveryLink {
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if requested != "" && iface.Name != requested {
			continue
		}
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast ||
			iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 ||
			!discoveryInterfaceName.MatchString(iface.Name) {
			continue
		}
		if requested == "" && (strings.HasPrefix(iface.Name, "docker") ||
			strings.HasPrefix(iface.Name, "veth") || strings.HasPrefix(iface.Name, "br-")) {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			prefix, err := netip.ParsePrefix(addr.String())
			if err == nil && prefix.Addr().Is4() &&
				(prefix.Addr().IsPrivate() || prefix.Addr().IsLinkLocalUnicast()) {
				return discoveryLink{name: iface.Name, ip: prefix.Addr()}
			}
		}
	}
	return discoveryLink{}
}

func (l discoveryLink) host() string {
	return fmt.Sprintf("tater-%x", l.ip.As4())
}

const discoveryConfig = base + "/avahi.conf"
const discoveryJail = base + "/wsdd"

func prepareDiscovery(link discoveryLink) error {
	if err := os.MkdirAll(discoveryJail, 0755); err != nil {
		return err
	}
	config := fmt.Sprintf(`[server]
host-name=%s
use-ipv4=yes
use-ipv6=no
allow-interfaces=%s
enable-dbus=no

[wide-area]
enable-wide-area=no

[publish]
publish-hinfo=no
publish-workstation=no
publish-domain=no

[reflector]
enable-reflector=no
`, link.host(), link.name)
	return writeRuntime(discoveryConfig, []byte(config))
}

type announcement struct {
	label string
	cmd   *exec.Cmd
	done  chan error
	retry time.Time
}

func (a *announcement) ensure(program string, args ...string) bool {
	if a.cmd != nil {
		select {
		case err := <-a.done:
			log.Printf("ROM Share %s discovery stopped: %v", a.label, err)
			a.cmd = nil
			a.retry = time.Now().Add(20 * time.Second)
		default:
			return true
		}
	}
	if time.Now().Before(a.retry) {
		return false
	}
	cmd := exec.Command(program, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		log.Printf("ROM Share %s discovery could not start: %v", a.label, err)
		a.retry = time.Now().Add(20 * time.Second)
		return false
	}
	done := make(chan error, 1)
	a.cmd, a.done = cmd, done
	go func() { done <- cmd.Wait() }()
	return true
}

func (a *announcement) stop() {
	if a.cmd == nil {
		return
	}
	_ = a.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-a.done:
	case <-time.After(2 * time.Second):
		_ = a.cmd.Process.Kill()
		<-a.done
	}
	a.cmd, a.done, a.retry = nil, nil, time.Time{}
}

func (s *supervisor) romShareReady() bool {
	s.Lock()
	enabled := s.roms.cfg.Enabled && s.roms.problem == "" && s.problem == "" && s.running()
	s.Unlock()
	return enabled && s.roms.checkFolder() == nil
}

func (s *supervisor) runROMDiscovery(ctx context.Context) {
	if os.Getenv("TATER_SMB_DISCOVERY") == "0" {
		return
	}
	requested := os.Getenv("TATER_SMB_DISCOVERY_INTERFACE")
	var current discoveryLink
	var retryConfig time.Time
	bonjour := announcement{label: "Bonjour"}
	windows := announcement{label: "Windows"}
	stop := func() {
		s.discoveryHost.Store("")
		bonjour.stop()
		windows.stop()
	}
	defer stop()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		var link discoveryLink
		if s.romShareReady() {
			link = discoveryLAN(requested)
		}
		if link != current {
			stop()
			current = discoveryLink{}
			if link.ip.IsValid() && !time.Now().Before(retryConfig) {
				if err := prepareDiscovery(link); err != nil {
					log.Printf("Could not configure ROM Share discovery: %v", err)
					retryConfig = time.Now().Add(20 * time.Second)
				} else {
					current = link
				}
			}
		}
		if current.ip.IsValid() {
			host := current.host() + ".local"
			id := uuid.NewSHA1(uuid.NameSpaceDNS, []byte(host))
			mdns := bonjour.ensure("/usr/sbin/avahi-daemon", "--no-chroot", "--file="+discoveryConfig)
			wsd := windows.ensure("/usr/sbin/wsdd", "-4", "-i", current.ip.String(), "-n", host, "-p",
				"-U", id.String(), "-u", "nobody:nogroup", "-c", discoveryJail)
			if mdns || wsd {
				s.discoveryHost.Store(host)
			} else {
				s.discoveryHost.Store("")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
