package certificate

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"sync"
	"time"
)

const (
	// Browsers accept a certificate by its fingerprint only if it is valid for
	// at most 14 days.
	ownValidity = 13 * day
	// ownTurn is how long each one is in use. Before that, it is announced for
	// as long, so a page that asked for the fingerprints within this time can
	// still connect. The last 3 days are never needed.
	ownTurn = 5 * day
)

// Own makes certificates that no authority knows, for a server that only its
// own computer can reach. Browsers accept them by their fingerprints. They are
// only in memory.
type Own struct {
	now func() time.Time

	mu           sync.Mutex
	inUse, after own
	turned       time.Time // when the one in use became that, and the next was made
}

type own struct {
	certificate *tls.Certificate
	fingerprint [sha256.Size]byte
}

// NewOwn makes the first two.
func NewOwn() (*Own, error) { return newOwn(time.Now) }

func newOwn(now func() time.Time) (*Own, error) {
	owns := &Own{now: now}
	_, _, err := owns.current()
	return owns, err
}

// Get returns the certificate in use, as tls.Config wants it.
func (owns *Own) Get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	inUse, _, err := owns.current()
	return inUse.certificate, err
}

// Fingerprints returns the SHA-256 of the certificate in use and of the next.
func (owns *Own) Fingerprints() [][sha256.Size]byte {
	inUse, after, err := owns.current()
	if err != nil {
		return nil
	}
	return [][sha256.Size]byte{inUse.fingerprint, after.fingerprint}
}

// current replaces them when it is time. It looks at the calendar each time,
// because the computer may have slept for weeks or its clock may have been set.
func (owns *Own) current() (inUse, after own, err error) {
	owns.mu.Lock()
	defer owns.mu.Unlock()
	now := owns.now().Round(0) // Without the clock that stands still in sleep.
	passed := now.Sub(owns.turned)
	if passed >= 0 && passed < ownTurn {
		return owns.inUse, owns.after, nil
	}
	next := owns.after
	if passed < 0 || passed > ownValidity-ownTurn {
		// It would end before its turn does, or nobody can say when that is.
		if next, err = makeOwn(now); err != nil {
			return own{}, own{}, err
		}
	}
	afterNext, err := makeOwn(now)
	if err != nil {
		return own{}, own{}, err
	}
	owns.inUse, owns.after, owns.turned = next, afterNext, now
	return owns.inUse, owns.after, nil
}

func makeOwn(now time.Time) (own, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader) // The kind that browsers require.
	if err != nil {
		return own{}, err
	}
	number, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return own{}, err
	}
	template := &x509.Certificate{
		SerialNumber: number, Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: now, NotAfter: now.Add(ownValidity),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	data, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return own{}, err
	}
	leaf, err := x509.ParseCertificate(data)
	if err != nil {
		return own{}, err
	}
	return own{&tls.Certificate{Certificate: [][]byte{data}, PrivateKey: key, Leaf: leaf}, sha256.Sum256(data)}, nil
}
