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
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"io"
	"log"
	"net"
	"strings"
)

// entropy is a buffered source of crypto/rand bytes. crypto/rand.Read is a
// getrandom syscall per call, so drawing every byte directly is slow when
// generating hundreds of millions of random values. The bufio.Reader amortizes
// the syscall over 64 KB while keeping the entropy source a real CSPRNG.
//
// NOT safe for concurrent use: every Rand* helper draws from this single shared
// reader without synchronization. A generator is expected to run on one
// goroutine; to draw values from multiple goroutines, serialize the calls
// yourself.
var entropy = bufio.NewReaderSize(rand.Reader, 64*1024)

func entropyByte() byte {
	b, err := entropy.ReadByte()
	if err != nil {
		log.Fatal(err)
	}
	return b
}

// entropyBytes fills dst from the buffered CSPRNG.
func entropyBytes(dst []byte) {
	if _, err := io.ReadFull(entropy, dst); err != nil {
		log.Fatal(err)
	}
}

func entropyUint32() uint32 {
	var b4 [4]byte
	entropyBytes(b4[:])
	return binary.BigEndian.Uint32(b4[:])
}

func entropyUint64() uint64 {
	var b8 [8]byte
	entropyBytes(b8[:])
	return binary.BigEndian.Uint64(b8[:])
}

// randUint64n returns an unbiased uint64 in [0, n). It panics if n == 0. It backs
// the weighted job draw, where the total weight is summed in uint64.
func randUint64n(n uint64) uint64 {
	if n == 0 {
		panic("generator: randUint64n: n must be > 0")
	}
	// thresh = 2^64 mod n: reject the low `thresh` values so the rest divides
	// evenly into n buckets (rejection sampling, no modulo bias).
	thresh := -n % n
	for {
		if v := entropyUint64(); v >= thresh {
			return v % n
		}
	}
}

// RandUint8n returns an unbiased random uint8 in [0, n). It panics if n == 0.
func RandUint8n(n uint8) uint8 {
	if n == 0 {
		panic("generator: RandUint8n: n must be > 0")
	}
	// Rejection sampling removes modulo bias: discard the final partial bucket
	// (the values in [limit, 256) that would otherwise skew small results high).
	limit := 256 - (256 % int(n))
	for {
		if v := int(entropyByte()); v < limit {
			return uint8(v % int(n))
		}
	}
}

// RandUint32n returns an unbiased random uint32 in [0, n). It panics if n == 0.
func RandUint32n(n uint32) uint32 {
	if n == 0 {
		panic("generator: RandUint32n: n must be > 0")
	}
	// Largest multiple of n that is <= 2^32, computed in uint64 so the power-of-two
	// case (where that multiple is exactly 2^32) does not overflow to 0.
	limit := (uint64(1) << 32) - ((uint64(1) << 32) % uint64(n))
	for {
		if v := uint64(entropyUint32()); v < limit {
			return uint32(v % uint64(n))
		}
	}
}

const randAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"

// RandString returns a random string of length n over [a-zA-Z0-9_]. It panics if
// n is negative.
func RandString(n int) string {
	if n < 0 {
		panic("generator: RandString: negative length")
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = randAlphabet[RandUint8n(byte(len(randAlphabet)))]
	}
	return string(b)
}

// RandomStringFt returns a random string whose length is in [lenFrom, lenTo).
// When lenTo <= lenFrom the length is exactly lenFrom, so RandomStringFt(n, n)
// yields an n-character string. It panics if lenFrom is negative.
func RandomStringFt(lenFrom, lenTo int) string {
	if lenFrom < 0 {
		panic("generator: RandomStringFt: negative lenFrom")
	}
	if lenTo <= lenFrom {
		return RandString(lenFrom)
	}
	// uint64 draw so a span >= 2^32 can't truncate to a wrong/zero modulus.
	return RandString(lenFrom + int(randUint64n(uint64(lenTo-lenFrom))))
}

// unicodeNameRunes is a curated set of multi-byte runes used (at low probability)
// in user names to exercise JSON escaping. Deliberately excludes '<', '>', '&' and
// U+2028/U+2029: Go's encoding/json escapes those by default but many servers do
// not, so they would break a byte-exact body comparison. Validate against the
// checker before adding any of them.
var unicodeNameRunes = []rune("àâäéèêëïîôöùûüçñáíóúãõ" +
	"АБВГДЕЖЗИЙКЛМНОПРСТУФ" +
	"あいうえおカキクケコ" +
	"日本語中文한국어")

// RandomName returns a random 1-2 word name. With low probability it returns a
// name built from multi-byte Unicode runes to exercise JSON escaping.
func RandomName() string {
	if RandUint8n(8) == 0 {
		return randomName(randomUnicodeWord)
	}
	return randomName(func() string { return RandomStringFt(5, 8) })
}

// randomName joins 1-2 space-separated words produced by word.
func randomName(word func() string) string {
	parts := 1 + RandUint8n(2)
	var b strings.Builder
	for i := uint8(0); i < parts; i++ {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word())
	}
	return b.String()
}

// randomUnicodeWord returns a 5-8 rune word drawn from unicodeNameRunes. Two such
// words plus a separator stay well under the 255-byte field limit (<= ~49 bytes,
// since the widest rune here is 3 bytes).
func randomUnicodeWord() string {
	runeCount := 5 + int(RandUint8n(4)) // 5..8 runes
	var b strings.Builder
	for j := 0; j < runeCount; j++ {
		b.WriteRune(unicodeNameRunes[RandUint32n(uint32(len(unicodeNameRunes)))])
	}
	return b.String()
}

// RandomPhone returns a random "+" followed by 12 digits.
func RandomPhone() string {
	var b [13]byte
	b[0] = '+'
	for i := 1; i < len(b); i++ {
		b[i] = '0' + RandUint8n(10)
	}
	return string(b[:])
}

// RandomIp returns a random IPv4 address inside cidr, covering the whole range
// including the network and broadcast addresses. It panics if cidr is not an
// IPv4 network.
func RandomIp(cidr *net.IPNet) net.IP {
	ip4 := cidr.IP.To4()
	if ip4 == nil || len(cidr.Mask) != net.IPv4len {
		panic("generator: RandomIp: cidr is not an IPv4 network")
	}
	mask := binary.BigEndian.Uint32(cidr.Mask)
	network := binary.BigEndian.Uint32(ip4) & mask
	hostSpan := ^mask // number of addresses in the block, minus one

	var off uint32
	if hostSpan == 0xffffffff {
		off = entropyUint32() // the whole IPv4 space; +1 would overflow
	} else {
		off = RandUint32n(hostSpan + 1)
	}

	ip := make(net.IP, net.IPv4len)
	binary.BigEndian.PutUint32(ip, network+off)
	return ip
}

// RandomCIDR returns a random IPv4 subnet (mask length 16..32) containing ip. It
// panics if ip is not an IPv4 address.
func RandomCIDR(ip net.IP) *net.IPNet {
	ip4 := ip.To4()
	if ip4 == nil {
		panic("generator: RandomCIDR: ip is not an IPv4 address")
	}
	mask := net.CIDRMask(int(RandUint8n(17)+16), 32)
	return &net.IPNet{
		IP:   ip4.Mask(mask),
		Mask: mask,
	}
}
