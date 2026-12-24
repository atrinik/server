package accounts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// Nobody guesses a code of 80 bits, so a plain hash of it is enough.
	inviteBytes = 10
	inviteGroup = 4

	// MostInvitedAccounts is for how many accounts one code can be.
	MostInvitedAccounts = 1_000
)

// inviteLetters are digits and letters that cannot be taken for each other.
var inviteLetters = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// inviteHash is the same for all ways in which people write a code.
func inviteHash(code string) []byte {
	code = strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(code))
	hash := sha256.Sum256([]byte(code))
	return hash[:]
}

// AddInvite makes a code that so many accounts can be created with until it
// ends. Only a hash of it is stored, so nobody can read it again.
func (store *Store) AddInvite(ctx context.Context, accounts int, ends time.Time) (string, error) {
	if accounts < 1 || accounts > MostInvitedAccounts || !ends.After(time.Now()) {
		return "", fmt.Errorf("an invite code is for 1 to %d accounts and ends in the future", MostInvitedAccounts)
	}
	random := make([]byte, inviteBytes)
	_, _ = rand.Read(random) // It never fails; Go ends the program instead.
	letters := inviteLetters.EncodeToString(random)
	var groups []string
	for ; letters != ""; letters = letters[inviteGroup:] {
		groups = append(groups, letters[:inviteGroup])
	}
	code := strings.Join(groups, "-")
	err := store.change(ctx, func(transaction *sql.Tx) error {
		now := time.Now().Unix()
		if _, err := transaction.ExecContext(ctx, "DELETE FROM invite WHERE accounts_left <= 0 OR ends_at <= ?", now); err != nil {
			return err
		}
		_, err := transaction.ExecContext(ctx, "INSERT INTO invite (code_hash, accounts_left, created_at, ends_at) VALUES (?, ?, ?, ?)",
			inviteHash(code), accounts, now, ends.Unix())
		return err
	})
	if err != nil {
		return "", fmt.Errorf("add invite: %w", err)
	}
	return code, nil
}

// CheckInvite returns ErrInvite if nobody can register with the code now.
func (store *Store) CheckInvite(ctx context.Context, code string) error {
	err := store.database.QueryRowContext(ctx, "SELECT 1 FROM invite WHERE code_hash = ? AND accounts_left > 0 AND ends_at > ?",
		inviteHash(code), time.Now().Unix()).Scan(new(int))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvite
	}
	return wrap("read invite", err)
}

// useInvite counts one account.
func useInvite(ctx context.Context, transaction *sql.Tx, code string) error {
	result, err := transaction.ExecContext(ctx, "UPDATE invite SET accounts_left = accounts_left - 1 WHERE code_hash = ? AND accounts_left > 0 AND ends_at > ?",
		inviteHash(code), time.Now().Unix())
	if err != nil {
		return err
	}
	if used, err := result.RowsAffected(); err != nil || used != 1 {
		return errors.Join(ErrInvite, err)
	}
	return nil
}
