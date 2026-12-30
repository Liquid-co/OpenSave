package store

import (
	"fmt"

	"github.com/jmoiron/sqlx"
)

// formerRulesKept is how many of a game's former lists are remembered. More
// than one counts: a device that was away for two changes still holds an
// agreement written under the first.
const formerRulesKept = 5

// NoteFormerRules records the list of files that shouldn't sync a game has
// been synced under until now. See migrations/0057_former_rules.sql for why.
func (s *Store) NoteFormerRules(gameID, rules string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := noteFormerRulesTx(tx, gameID, rules); err != nil {
		return err
	}
	return tx.Commit()
}

func noteFormerRulesTx(tx *sqlx.Tx, gameID, rules string) error {
	if _, err := tx.Exec(`DELETE FROM former_rules WHERE game_id = ? AND rules = ?`, gameID, rules); err != nil {
		return fmt.Errorf("record the former exclusions of %s: %w", gameID, err)
	}
	if _, err := tx.Exec(`INSERT INTO former_rules (game_id, rules) SELECT ?, ? WHERE `+gameIsTracked, gameID, rules, gameID); err != nil {
		return fmt.Errorf("record the former exclusions of %s: %w", gameID, err)
	}
	if _, err := tx.Exec(`DELETE FROM former_rules WHERE game_id = ? AND seq NOT IN
		(SELECT seq FROM former_rules WHERE game_id = ? ORDER BY seq DESC LIMIT ?)`, gameID, gameID, formerRulesKept); err != nil {
		return fmt.Errorf("record the former exclusions of %s: %w", gameID, err)
	}
	return nil
}

// FormerRules returns the lists recorded by NoteFormerRules, the latest first.
func (s *Store) FormerRules(gameID string) (rules []string) {
	_ = s.db.Select(&rules, `SELECT rules FROM former_rules WHERE game_id = ? ORDER BY seq DESC`, gameID)
	return rules
}
