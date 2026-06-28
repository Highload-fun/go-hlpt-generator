// go-hlpt-generator - a Go library for generating hlpt task files
// Copyright (C) 2024-2026 Sergey Svistunov
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.
//
// SPDX-License-Identifier: GPL-3.0-or-later

package generator

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestRandomIp(t *testing.T) {
	_, cidr, err := net.ParseCIDR("192.168.0.0/16")
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("%s", RandomIp(cidr))
}

func TestRandomCIDR(t *testing.T) {
	t.Logf("%s", RandomCIDR(net.ParseIP("192.168.125.125")).String())
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// TestRandomNameMultiWord verifies the FIX 1 regression: RandomName must be able
// to produce multi-word names (previously the second word overwrote the first).
func TestRandomNameMultiWord(t *testing.T) {
	found := false
	for i := 0; i < 100000 && !found; i++ {
		name := RandomName()
		if !strings.Contains(name, " ") || !isASCII(name) {
			continue
		}
		for _, part := range strings.Split(name, " ") {
			if l := len(part); l < 5 || l > 7 {
				t.Fatalf("ASCII name part %q length %d, want 5..7 (name=%q)", part, l, name)
			}
		}
		found = true
	}
	if !found {
		t.Fatal("never produced a multi-word ASCII name")
	}
}

// TestRandUintModulo runs enough draws to force several entropy-buffer refills and
// asserts the modulo range is respected for power- and non-power-of-two moduli.
func TestRandUintModulo(t *testing.T) {
	for _, n := range []uint8{1, 2, 3, 7, 10, 255} {
		for i := 0; i < 100000; i++ {
			if v := RandUint8n(n); v >= n {
				t.Fatalf("RandUint8n(%d) = %d out of range", n, v)
			}
		}
	}
	for _, n := range []uint32{1, 3, 256, 1000, 65536, 65537} { // includes powers of two
		for i := 0; i < 100000; i++ {
			if v := RandUint32n(n); v >= n {
				t.Fatalf("RandUint32n(%d) = %d out of range", n, v)
			}
		}
	}
}

// TestRandUint8nUnbiased guards the rejection-sampling fix. Over many draws the
// buckets must be near-uniform; the old `% n` bias skewed the first 256%62 = 8
// values ~25% high for n = 62 (RandString's alphabet), which this tolerance
// rejects while leaving ample margin against ordinary sampling noise.
func TestRandUint8nUnbiased(t *testing.T) {
	const n = 62
	const perBucket = 20000
	const samples = n * perBucket // ~1.24M draws

	counts := make([]int, n)
	for i := 0; i < samples; i++ {
		counts[RandUint8n(n)]++
	}
	for v, c := range counts {
		// Expected perBucket; allow 8% drift. Bias would push low buckets ~25% high.
		if c < perBucket*92/100 || c > perBucket*108/100 {
			t.Fatalf("bucket %d count %d deviates >8%% from expected %d (modulo bias regression?)", v, c, perBucket)
		}
	}
}

// TestRandStringLength checks exact length and alphabet membership, including a
// size that straddles the 64KB entropy buffer.
func TestRandStringLength(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"
	allowed := map[rune]bool{}
	for _, r := range alphabet {
		allowed[r] = true
	}

	for _, n := range []int{0, 1, 16, 100, 70000} {
		s := RandString(n)
		if len(s) != n {
			t.Fatalf("RandString(%d) length = %d", n, len(s))
		}
		for _, r := range s {
			if !allowed[r] {
				t.Fatalf("RandString produced %q outside alphabet", r)
			}
		}
	}
}

// TestRandomNameUnicodeWithinLimit checks the R3 Unicode-name path stays within the
// 255-byte field limit and round-trips losslessly through encoding/json.
func TestRandomNameUnicodeWithinLimit(t *testing.T) {
	sawNonASCII := false
	for i := 0; i < 100000; i++ {
		name := RandomName()
		if len(name) > 255 {
			t.Fatalf("name exceeds 255 bytes: %d (%q)", len(name), name)
		}

		b, err := json.Marshal(name)
		if err != nil {
			t.Fatal(err)
		}
		var back string
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if back != name {
			t.Fatalf("JSON round-trip changed name %q -> %q", name, back)
		}

		if !isASCII(name) {
			sawNonASCII = true
		}
	}
	if !sawNonASCII {
		t.Fatal("never produced a non-ASCII name")
	}
}

// TestRandUintZeroPanics: a zero modulus must fail with a clear message, not a
// raw "integer divide by zero".
func TestRandUintZeroPanics(t *testing.T) {
	assertPanic(t, "RandUint8n(0)", func() { RandUint8n(0) })
	assertPanic(t, "RandUint32n(0)", func() { RandUint32n(0) })
}

func TestRandStringNegativePanics(t *testing.T) {
	assertPanic(t, "RandString(-1)", func() { RandString(-1) })
}

// TestRandomStringFtNegativePanics: a negative lenFrom must panic deterministically
// (regardless of the RNG draw), not flakily depending on the length it computes.
func TestRandomStringFtNegativePanics(t *testing.T) {
	for i := 0; i < 1000; i++ {
		assertPanic(t, "RandomStringFt(-1, 10)", func() { RandomStringFt(-1, 10) })
	}
}

// TestRandomStringFtEdgeBounds: equal bounds must yield exactly lenFrom (a common
// "fixed length" call), and inverted bounds must not underflow into a huge alloc.
func TestRandomStringFtEdgeBounds(t *testing.T) {
	if got := RandomStringFt(8, 8); len(got) != 8 {
		t.Fatalf("RandomStringFt(8,8) length = %d, want 8", len(got))
	}
	if got := RandomStringFt(8, 4); len(got) != 8 {
		t.Fatalf("RandomStringFt(8,4) length = %d, want 8 (no underflow)", len(got))
	}
	if got := RandomStringFt(0, 0); len(got) != 0 {
		t.Fatalf("RandomStringFt(0,0) length = %d, want 0", len(got))
	}
}

// TestRandomIpIncludesTopAddress is the off-by-one regression: the highest
// address of the block must be reachable.
func TestRandomIpIncludesTopAddress(t *testing.T) {
	_, cidr, err := net.ParseCIDR("192.168.0.0/30") // .0 .1 .2 .3
	if err != nil {
		t.Fatal(err)
	}
	seenTop := false
	for i := 0; i < 100000 && !seenTop; i++ {
		if RandomIp(cidr).Equal(net.ParseIP("192.168.0.3")) {
			seenTop = true
		}
	}
	if !seenTop {
		t.Fatal("RandomIp never produced the top address 192.168.0.3")
	}
}

// TestRandomIpWithinCidr: every draw must stay inside the block.
func TestRandomIpWithinCidr(t *testing.T) {
	_, cidr, err := net.ParseCIDR("10.1.2.0/28")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100000; i++ {
		if ip := RandomIp(cidr); !cidr.Contains(ip) {
			t.Fatalf("RandomIp produced %s outside %s", ip, cidr)
		}
	}
}

// TestRandomIpFullRange exercises the 0.0.0.0/0 path that would overflow a naive
// span+1.
func TestRandomIpFullRange(t *testing.T) {
	_, cidr, err := net.ParseCIDR("0.0.0.0/0")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if ip := RandomIp(cidr); ip.To4() == nil {
			t.Fatalf("RandomIp(/0) returned a non-IPv4 address: %v", ip)
		}
	}
}

func TestRandomIpRejectsIPv6(t *testing.T) {
	_, cidr, err := net.ParseCIDR("2001:db8::/32")
	if err != nil {
		t.Fatal(err)
	}
	assertPanic(t, "RandomIp(ipv6)", func() { RandomIp(cidr) })
}

// TestRandomCidrIPv4 is the regression for ip.Mask returning a nil network on a
// 16-byte IP: the result must be a usable IPv4 network containing ip.
func TestRandomCidrIPv4(t *testing.T) {
	ip := net.ParseIP("192.168.5.5")
	for i := 0; i < 1000; i++ {
		c := RandomCIDR(ip)
		if c.IP.To4() == nil {
			t.Fatalf("RandomCIDR produced a non-IPv4 network IP: %v", c.IP)
		}
		if !c.Contains(ip) {
			t.Fatalf("RandomCIDR %s does not contain its seed %s", c, ip)
		}
	}
}

func TestRandomCidrRejectsIPv6(t *testing.T) {
	assertPanic(t, "RandomCIDR(ipv6)", func() { RandomCIDR(net.ParseIP("2001:db8::1")) })
}
