package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// The first choice of the OWASP password storage guide for Argon2id with little
// memory: 19 MiB, 2 passes, 1 lane.
const (
	argonMemory = 19 * 1024
	argonPasses = 2
	argonLanes  = 1
	saltBytes   = 16
	keyBytes    = 32

	// Bounds for a stored password, so that a damaged or imported one cannot
	// take the server's memory.
	maximumMemory = 128 * 1024
	maximumPasses = 16
	maximumLanes  = 8
)

var errPasswordMethod = errors.New("stored password has an unknown method or is damaged")

// The work for a name that does not exist. No password matches it: its key is
// not the result of any known one.
var decoy = encodePassword(make([]byte, saltBytes), make([]byte, keyBytes))

func hashPassword(password string) string {
	salt := make([]byte, saltBytes)
	_, _ = rand.Read(salt) // It never fails; Go ends the program instead.
	return encodePassword(salt, argon2.IDKey([]byte(password), salt, argonPasses, argonMemory, argonLanes, keyBytes))
}

// encodePassword names the method, so that others can be added beside it.
func encodePassword(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonPasses, argonLanes,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func checkPassword(stored, password string) (bool, error) {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false, errPasswordMethod
	}
	var memory, passes uint32
	var lanes uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &lanes); err != nil ||
		parts[3] != fmt.Sprintf("m=%d,t=%d,p=%d", memory, passes, lanes) ||
		passes < 1 || passes > maximumPasses || lanes < 1 || lanes > maximumLanes ||
		memory < 8*uint32(lanes) || memory > maximumMemory {
		return false, errPasswordMethod
	}
	salt, saltErr := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if saltErr != nil || keyErr != nil || len(salt) < 8 || len(salt) > 64 || len(key) < 16 || len(key) > 64 {
		return false, errPasswordMethod
	}
	actual := argon2.IDKey([]byte(password), salt, passes, memory, lanes, uint32(len(key)))
	return subtle.ConstantTimeCompare(actual, key) == 1, nil
}

const (
	checksAtOnce  = 2
	checksWaiting = 32
	longestWait   = 5 * time.Second
)

// gate lets few passwords be checked at once, because each takes much memory
// and time. A few more wait, and the rest is turned away.
type gate struct {
	admitted chan struct{}
	running  chan struct{}
}

func newGate() *gate {
	return &gate{admitted: make(chan struct{}, checksAtOnce+checksWaiting), running: make(chan struct{}, checksAtOnce)}
}

func (gate *gate) enter(ctx context.Context) error {
	select {
	case gate.admitted <- struct{}{}:
	default:
		return ErrBusy
	}
	timer := time.NewTimer(longestWait)
	defer timer.Stop()
	select {
	case gate.running <- struct{}{}:
		return nil
	case <-timer.C:
		<-gate.admitted
		return ErrBusy
	case <-ctx.Done():
		<-gate.admitted
		return ctx.Err()
	}
}

func (gate *gate) leave() {
	<-gate.running
	<-gate.admitted
}
