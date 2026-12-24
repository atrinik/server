// Package certificate reads the server's certificate from the files that the
// operator's own tool renews, and picks up a new one while the server runs.
package certificate

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"time"
)

const (
	maximumBytes = 1 << 20
	day          = 24 * time.Hour
)

// problem is why files cannot be used: a word for the log and a sentence for
// people. Neither holds anything from inside the files.
type problem struct{ reason, text string }

func (problem *problem) Error() string { return problem.text }

var (
	errMissing     = &problem{"missing", "the certificate or its key is not there"}
	errUnreadable  = &problem{"unreadable", "the certificate or its key cannot be read, or is not an ordinary small file"}
	errBroken      = &problem{"broken", "the certificate and its key are damaged, have a password, or do not belong together"}
	errNotYetValid = &problem{"not-yet-valid", "the certificate is not valid yet; is the clock right?"}
	errExpired     = &problem{"expired", "the certificate has expired"}
)

// Files is the certificate in two files. Any number of connections may use it
// while one goroutine watches.
type Files struct {
	certificate, key string
	current          atomic.Pointer[tls.Certificate]

	// Only for whoever watches.
	inForce    [sha256.Size]byte
	complaint  *problem
	complained time.Time
	warned     time.Time
}

// Open reads the certificate and its key, both in PEM. The first file also has
// the certificates between it and the authority.
func Open(certificate, key string) (*Files, error) { return open(certificate, key, time.Now()) }

func open(certificate, key string, now time.Time) (*Files, error) {
	files := &Files{certificate: certificate, key: key}
	loaded, content, problem := files.load(now)
	if problem != nil {
		return nil, problem
	}
	files.current.Store(loaded)
	files.inForce = content
	return files, nil
}

// Get returns the certificate in force, as tls.Config wants it.
func (files *Files) Get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return files.current.Load(), nil
}

// News is what the operator should know.
type News struct {
	// Renewed says that a new certificate is in force.
	Renewed bool
	// Problem says why the files cannot be used, so that the old certificate
	// stays in force. Empty if they can.
	Problem string
	// DaysLeft of the certificate in force; negative once it has expired.
	DaysLeft int64
}

// Watch looks at the files that often until ctx ends, and tells what is new.
// What stays wrong is told again once a day, and so is a certificate that has
// less than a quarter of its time left.
func (files *Files) Watch(ctx context.Context, every time.Duration, tell func(News)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if news, ok := files.look(time.Now()); ok {
			tell(news)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (files *Files) look(now time.Time) (News, bool) {
	loaded, content, problem := files.load(now)
	news := News{}
	switch {
	case content == files.inForce:
		// Nothing new, also if it has expired by now.
		files.complaint = nil
	case problem != nil:
		if problem != files.complaint || now.Sub(files.complained) >= day {
			files.complaint, files.complained = problem, now
			news.Problem = problem.reason
		}
	default:
		files.current.Store(loaded)
		files.inForce, files.complaint, files.warned = content, nil, time.Time{}
		news.Renewed = true
	}
	leaf := files.current.Load().Leaf
	left := leaf.NotAfter.Sub(now)
	news.DaysLeft = int64(left / day)
	if left%day < 0 {
		news.DaysLeft--
	}
	ending := left < leaf.NotAfter.Sub(leaf.NotBefore)/4 && now.Sub(files.warned) >= day
	if ending {
		files.warned = now
	}
	return news, news.Renewed || news.Problem != "" || ending
}

// load also returns what identifies the content, if it could be read.
func (files *Files) load(now time.Time) (*tls.Certificate, [sha256.Size]byte, *problem) {
	var content [sha256.Size]byte
	certificate, problem := read(files.certificate)
	if problem != nil {
		return nil, content, problem
	}
	key, problem := read(files.key)
	if problem != nil {
		return nil, content, problem
	}
	first, second := sha256.Sum256(certificate), sha256.Sum256(key)
	content = sha256.Sum256(append(first[:], second[:]...))
	loaded, err := tls.X509KeyPair(certificate, key)
	switch {
	case err != nil:
		return nil, content, errBroken
	case now.Before(loaded.Leaf.NotBefore):
		return nil, content, errNotYetValid
	case now.After(loaded.Leaf.NotAfter):
		return nil, content, errExpired
	}
	return &loaded, content, nil
}

func read(name string) ([]byte, *problem) {
	about, err := os.Stat(name) // First, because opening a pipe would wait.
	if errors.Is(err, os.ErrNotExist) {
		return nil, errMissing
	}
	if err != nil || !about.Mode().IsRegular() || about.Size() > maximumBytes {
		return nil, errUnreadable
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, errUnreadable
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maximumBytes+1))
	if err != nil || len(data) > maximumBytes {
		return nil, errUnreadable
	}
	return data, nil
}
