package hostparse

import (
	"fmt"
	"math/big"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const MaxHosts = 4096

var (
	whitespaceOrComma = regexp.MustCompile(`[\s,]+`)
	hostnameLabelRe   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

// Parse splits input by whitespace/commas, expands IPv4/IPv6 CIDR and IP ranges,
// validates hostnames (including hyphenated names like bmc-node-01.lab), deduplicates
// case-insensitively, and enforces MaxHosts.
func Parse(input string) ([]string, error) {
	rawTokens := whitespaceOrComma.Split(strings.TrimSpace(input), -1)
	var hosts []string
	seen := make(map[string]struct{})
	for _, token := range rawTokens {
		if token == "" {
			continue
		}
		expanded, err := expandToken(token)
		if err != nil {
			return nil, err
		}
		for _, host := range expanded {
			key := strings.ToLower(host)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			hosts = append(hosts, host)
			if len(hosts) > MaxHosts {
				return nil, fmt.Errorf("host count exceeds %d", MaxHosts)
			}
		}
	}
	if len(hosts) == 0 {
		return nil, fmt.Errorf("enter at least one BMC address")
	}
	return hosts, nil
}

// CanonicalHost trims brackets around IPv6 addresses and normalizes IP text or lowercase hostnames.
func CanonicalHost(host string) string {
	host = strings.TrimSpace(host)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}
	return strings.ToLower(host)
}

// HostForURL wraps IPv6 literals in brackets for use inside URL authorities.
func HostForURL(host string) string {
	host = CanonicalHost(host)
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is6() {
		return "[" + addr.String() + "]"
	}
	return host
}

// ValidateSingleHost verifies that host is a single IP literal or RFC-valid hostname
// (no scheme, path, port, or whitespace).
func ValidateSingleHost(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return fmt.Errorf("host address cannot be empty")
	}
	if strings.Contains(host, "://") || strings.Contains(host, "/") {
		return fmt.Errorf("enter only an IP or hostname; set protocol and port in their own fields: %s", host)
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		inner := host[1 : len(host)-1]
		if _, err := netip.ParseAddr(inner); err == nil {
			return nil
		}
		return fmt.Errorf("invalid IPv6 address: %s", host)
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	if strings.Contains(host, ":") {
		return fmt.Errorf("enter only an IP or hostname; set port in its own field: %s", host)
	}
	if isValidHostname(host) {
		return nil
	}
	return fmt.Errorf("cannot resolve host address: %s", host)
}

func isValidHostname(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	trimmed := strings.TrimSuffix(host, ".")
	if len(trimmed) == 0 {
		return false
	}
	labels := strings.Split(trimmed, ".")
	for _, label := range labels {
		if !hostnameLabelRe.MatchString(label) {
			return false
		}
	}
	return true
}

func expandToken(token string) ([]string, error) {
	if strings.Contains(token, "/") {
		return expandCIDR(token)
	}
	// Only treat '-' as an IP range when the substring before the first '-' is a valid IP address.
	// This prevents hyphenated hostnames like "bmc-node-01.lab" from failing as invalid ranges.
	if idx := strings.IndexByte(token, '-'); idx > 0 {
		if _, err := netip.ParseAddr(strings.Trim(token[:idx], "[]")); err == nil {
			return expandRange(token)
		}
	}
	host := CanonicalHost(token)
	if err := ValidateSingleHost(host); err != nil {
		return nil, err
	}
	return []string{host}, nil
}

func expandCIDR(token string) ([]string, error) {
	prefix, err := netip.ParsePrefix(token)
	if err != nil {
		return nil, fmt.Errorf("invalid CIDR address: %s", token)
	}
	prefix = prefix.Masked()
	addr := prefix.Addr()
	bits := 32
	if addr.Is6() {
		bits = 128
	}
	hostBits := bits - prefix.Bits()
	count := new(big.Int).Lsh(big.NewInt(1), uint(hostBits))
	if count.Cmp(big.NewInt(MaxHosts)) > 0 {
		return nil, fmt.Errorf("range %s exceeds %d addresses", token, MaxHosts)
	}
	start := addrToBigInt(addr)
	mask := new(big.Int).Sub(count, big.NewInt(1))
	end := new(big.Int).Add(start, mask)
	// Skip network and broadcast addresses for conventional subnets.
	if (addr.Is4() && prefix.Bits() <= 30) || (addr.Is6() && prefix.Bits() <= 126) {
		start.Add(start, big.NewInt(1))
		end.Sub(end, big.NewInt(1))
	}
	return enumerateRange(start, end, addr.Is6()), nil
}

func expandRange(token string) ([]string, error) {
	parts := strings.SplitN(token, "-", 2)
	startAddr, err := netip.ParseAddr(strings.Trim(parts[0], "[]"))
	if err != nil {
		return nil, fmt.Errorf("invalid address range: %s", token)
	}
	startAddr = startAddr.Unmap()
	endText := strings.Trim(parts[1], "[]")
	var endAddr netip.Addr
	if !strings.Contains(endText, ".") && !strings.Contains(endText, ":") {
		if !startAddr.Is4() {
			return nil, fmt.Errorf("shorthand ranges support IPv4 only: %s", token)
		}
		last, err := strconv.Atoi(endText)
		b := startAddr.As4()
		if err != nil || last < int(b[3]) || last > 255 {
			return nil, fmt.Errorf("invalid range end value: %s", token)
		}
		b[3] = byte(last)
		endAddr = netip.AddrFrom4(b)
	} else {
		endAddr, err = netip.ParseAddr(endText)
		if err != nil {
			return nil, fmt.Errorf("invalid address range: %s", token)
		}
		endAddr = endAddr.Unmap()
	}
	if startAddr.Is4() != endAddr.Is4() {
		return nil, fmt.Errorf("address range uses different IP versions: %s", token)
	}
	start := addrToBigInt(startAddr)
	end := addrToBigInt(endAddr)
	if end.Cmp(start) < 0 {
		return nil, fmt.Errorf("range end is earlier than range start: %s", token)
	}
	count := new(big.Int).Add(new(big.Int).Sub(end, start), big.NewInt(1))
	if count.Cmp(big.NewInt(MaxHosts)) > 0 {
		return nil, fmt.Errorf("range %s exceeds %d addresses", token, MaxHosts)
	}
	return enumerateRange(start, end, startAddr.Is6()), nil
}

func addrToBigInt(addr netip.Addr) *big.Int {
	return new(big.Int).SetBytes(addr.AsSlice())
}

func enumerateRange(start, end *big.Int, is6 bool) []string {
	size := 4
	if is6 {
		size = 16
	}
	var out []string
	cur := new(big.Int).Set(start)
	one := big.NewInt(1)
	buf := make([]byte, size)
	for cur.Cmp(end) <= 0 {
		clear(buf)
		cur.FillBytes(buf)
		addr, ok := netip.AddrFromSlice(buf)
		if ok {
			out = append(out, addr.String())
		}
		cur.Add(cur, one)
	}
	return out
}
