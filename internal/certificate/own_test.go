package certificate

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"slices"
	"testing"
	"time"
)

func TestOwnCertificatesAreReplacedInTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2027, 1, 1, 0, 0, 0, 5, time.UTC)
	owns, err := newOwn(func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	// check returns the certificate that a browser gets now.
	check := func() [sha256.Size]byte {
		t.Helper()
		certificate, err := owns.Get(nil)
		if err != nil {
			t.Fatal(err)
		}
		leaf := certificate.Leaf
		key, isECDSA := leaf.PublicKey.(*ecdsa.PublicKey)
		if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) || leaf.NotAfter.Sub(leaf.NotBefore) != 13*day || !isECDSA || key.Curve != elliptic.P256() {
			t.Fatal("a browser would refuse it at", now, leaf.NotBefore, leaf.NotAfter)
		}
		fingerprint := sha256.Sum256(certificate.Certificate[0])
		if said := owns.Fingerprints(); len(said) != 2 || said[0] != fingerprint || said[1] == fingerprint {
			t.Fatal("other fingerprints are told")
		}
		return fingerprint
	}
	first, used := check(), 1
	last := first
	for range 60 * 24 { // Two months, looked at every hour.
		announced := owns.Fingerprints()
		now = now.Add(time.Hour)
		current := check()
		if !slices.Contains(announced, current) {
			t.Fatal("a page that asked an hour ago cannot connect")
		}
		if current != last {
			last, used = current, used+1
		}
	}
	if used != 13 {
		t.Fatal("certificates used:", used)
	}
	announced := owns.Fingerprints()
	now = now.Add(ownTurn - time.Hour)
	if !slices.Contains(announced, check()) {
		t.Fatal("a page that asked 5 days ago cannot connect")
	}
	for _, passed := range []time.Duration{6 * day, 8 * day, 8*day + 1, 9 * day, 13 * day, 100 * day, -time.Second, -50 * day} {
		now = now.Add(passed) // The computer slept, or its clock was set.
		check()
		now = now.Add(ownTurn - 1)
		check() // It lasts for its whole turn.
	}
}

func TestOwnCertificateIsAlwaysAnother(t *testing.T) {
	t.Parallel()
	one, err := NewOwn()
	if err != nil {
		t.Fatal(err)
	}
	two, err := NewOwn()
	if err != nil {
		t.Fatal(err)
	}
	a, b := one.Fingerprints(), two.Fingerprints()
	if bytes.Equal(a[0][:], b[0][:]) || a[0] == a[1] {
		t.Fatal("the same certificate twice")
	}
}
