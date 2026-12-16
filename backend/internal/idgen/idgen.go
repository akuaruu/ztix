// Package idgen membuat ID dan token acak memakai crypto/rand.
package idgen

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// UUID mengembalikan UUID v4.
func UUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand tidak seharusnya gagal
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

// Token mengembalikan token acak base64url dari n byte.
// Untuk QR e-ticket dipakai 32 byte (256 bit), memenuhi NFR-04 (minimal 128 bit).
func Token(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// OrderCode membuat kode order yang mudah dibaca, misalnya ZTX-20261207-7K3Q9M.
// Kode ini dikirim sebagai order_id ke payment gateway.
func OrderCode(now time.Time) string {
	const alphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	var sb strings.Builder
	for _, x := range b {
		sb.WriteByte(alphabet[int(x)%len(alphabet)])
	}
	return fmt.Sprintf("ZTX-%s-%s", now.Format("20060102"), sb.String())
}
