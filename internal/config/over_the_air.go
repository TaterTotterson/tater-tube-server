package config

import (
	"net/netip"
	"strings"
)

const DefaultHDHomeRunAddress = "hdhomerun.local"

type OverTheAirConfig struct {
	HDHomeRunAddress string `yaml:"hdhomerun_address" mapstructure:"hdhomerun_address" json:"hdhomerun_address"`
}

// An empty address selects discovery. Explicit addresses must use private IPv4.
func ParseHDHomeRunAddress(host string) (netip.Addr, bool) {
	if host == "" || strings.EqualFold(host, DefaultHDHomeRunAddress) {
		return netip.Addr{}, true
	}
	ip, err := netip.ParseAddr(host)
	return ip, err == nil && ip.Is4() && ip.IsPrivate()
}
