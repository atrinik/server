package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
)

// MostCharacters is how many characters an account can have.
const MostCharacters = play.MaximumCharacters

var (
	// ErrTooMany means that the account has as many characters as it can have.
	ErrTooMany = errors.New("the account has too many characters")
	// ErrNotNameless means that there is no such character that wants a name.
	ErrNotNameless = errors.New("this character cannot get a name")
)

// Character is what the list of characters says.
type Character struct {
	ID session.Character
	// Name is empty if the player has to choose one first.
	Name string
	// Look is the name of a definition in the world, or empty for the usual one.
	Look string
	// Saved is when it was saved last, or zero if it was never in the world.
	Saved time.Time
	// At is where it was then, if that can be read.
	At *character.Place
}

// RefuseNames sets the words that no name of a new character may have in it.
func (store *Store) RefuseNames(words []string) {
	store.refused = nil
	for _, word := range words {
		if word = lettersOf(word); word != "" {
			store.refused = append(store.refused, word)
		}
	}
}

// lettersOf leaves out what can be put between the letters of a word.
func lettersOf(name string) string {
	return strings.NewReplacer(" ", "", "-", "", "'", "").Replace(strings.ToLower(name))
}

// checkName does not say why a name is refused.
func (store *Store) checkName(name string) error {
	if !play.IsCharacterName(name) {
		return ErrName
	}
	letters := lettersOf(name)
	for _, word := range store.refused {
		if strings.Contains(letters, word) {
			return ErrName
		}
	}
	return nil
}

// Characters returns those of an account, the oldest first.
func (store *Store) Characters(ctx context.Context, account session.Account) ([]Character, error) {
	rows, err := store.database.QueryContext(ctx,
		`SELECT id, coalesce(name, ''), look, coalesce(saved_at, 0), coalesce(data, '') FROM character
		 LEFT JOIN character_part ON character_id = id AND part = ? WHERE account_id = ? ORDER BY id`, character.PartSelf, account)
	if err != nil {
		return nil, fmt.Errorf("read characters: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var all []Character
	for rows.Next() {
		var one Character
		var saved int64
		var self []byte
		if err := rows.Scan(&one.ID, &one.Name, &one.Look, &saved, &self); err != nil {
			return nil, fmt.Errorf("read characters: %w", err)
		}
		if saved != 0 {
			one.Saved = time.Unix(saved, 0)
		}
		var state character.State
		if len(self) > 0 && state.Decode(character.PartSelf, self) == nil {
			one.At = &state.Self.At
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read characters: %w", err)
	}
	return all, nil
}

// FirstCharacter creates a character without a name for an account that has none,
// for a page that knows nothing of names. If there is one by now, it returns that.
func (store *Store) FirstCharacter(ctx context.Context, account session.Account) (session.Character, error) {
	var first session.Character
	err := store.change(ctx, func(transaction *sql.Tx) error {
		err := transaction.QueryRowContext(ctx, "SELECT id FROM character WHERE account_id = ? ORDER BY id LIMIT 1", account).Scan(&first)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return transaction.QueryRowContext(ctx, "INSERT INTO character (account_id, look, created_at) VALUES (?, '', ?) RETURNING id", account, time.Now().Unix()).Scan(&first)
	})
	if err != nil {
		return 0, wrap("make character", err)
	}
	return first, nil
}

// MakeCharacter creates a character.
func (store *Store) MakeCharacter(ctx context.Context, account session.Account, name, look string) (session.Character, error) {
	if err := store.checkName(name); err != nil {
		return 0, err
	}
	var made session.Character
	err := store.change(ctx, func(transaction *sql.Tx) error {
		var count int
		if err := transaction.QueryRowContext(ctx, "SELECT count(*) FROM character WHERE account_id = ?", account).Scan(&count); err != nil {
			return err
		}
		if count >= MostCharacters {
			return ErrTooMany
		}
		err := transaction.QueryRowContext(ctx,
			"INSERT INTO character (account_id, name, name_key, look, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id",
			account, name, strings.ToLower(name), look, time.Now().Unix()).Scan(&made)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNameTaken
		}
		return err
	})
	if err != nil {
		return 0, wrap("make character", err)
	}
	return made, nil
}

// NameCharacter gives a name to a character of the account that has none.
func (store *Store) NameCharacter(ctx context.Context, account session.Account, id session.Character, name string) error {
	if err := store.checkName(name); err != nil {
		return err
	}
	return wrap("name character", store.change(ctx, func(transaction *sql.Tx) error {
		// First, so that a request that cannot succeed tells nothing about names.
		err := transaction.QueryRowContext(ctx, "SELECT 1 FROM character WHERE id = ? AND account_id = ? AND name IS NULL", id, account).Scan(new(int))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotNameless
		} else if err != nil {
			return err
		}
		result, err := transaction.ExecContext(ctx, "UPDATE OR IGNORE character SET name = ?, name_key = ? WHERE id = ?", name, strings.ToLower(name), id)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil {
			return err
		} else if changed != 1 {
			return ErrNameTaken
		}
		return nil
	}))
}

// Load returns what was saved of a character. It is empty if nothing was. If
// something cannot be read, the character must not play: it would be saved
// without that.
func (store *Store) Load(ctx context.Context, id session.Character) (character.State, error) {
	var state character.State
	rows, err := store.database.QueryContext(ctx, "SELECT part, data FROM character_part WHERE character_id = ?", id)
	if err != nil {
		return state, fmt.Errorf("read character: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var part character.Part
		var data []byte
		if err := rows.Scan(&part, &data); err != nil {
			return character.State{}, fmt.Errorf("read character: %w", err)
		}
		if err := state.Decode(part, data); err != nil {
			return character.State{}, fmt.Errorf("read character: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return character.State{}, fmt.Errorf("read character: %w", err)
	}
	return state, nil
}

// Save writes the changed parts of all these characters, or nothing. One that
// cannot be written stops all: it may share an item with another.
func (store *Store) Save(ctx context.Context, all []saving.Saved) error {
	type row struct {
		id   session.Character
		part character.Part
		data []byte
	}
	var rows []row
	for index := range all {
		if err := all[index].State.Encode(all[index].Changed, func(part character.Part, data []byte) error {
			rows = append(rows, row{all[index].ID, part, data})
			return nil
		}); err != nil {
			return fmt.Errorf("save characters: %w", err)
		}
	}
	err := store.change(ctx, func(transaction *sql.Tx) error {
		mark, err := transaction.PrepareContext(ctx, "UPDATE character SET saved_at = ? WHERE id = ?")
		if err != nil {
			return err
		}
		put, err := transaction.PrepareContext(ctx, `INSERT INTO character_part (character_id, part, data) VALUES (?, ?, ?)
			ON CONFLICT (character_id, part) DO UPDATE SET data = excluded.data`)
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		for _, one := range all {
			if _, err := mark.ExecContext(ctx, now, one.ID); err != nil {
				return err
			}
		}
		for _, row := range rows {
			if row.data == nil {
				_, err = transaction.ExecContext(ctx, "DELETE FROM character_part WHERE character_id = ? AND part = ?", row.id, row.part)
			} else {
				_, err = put.ExecContext(ctx, row.id, row.part, string(row.data))
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("save characters: %w", err)
	}
	return nil
}
