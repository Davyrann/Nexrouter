package storage

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

const comboColumns = `id, name, COALESCE(kind,'llm'), models, COALESCE(contextWindow,0), COALESCE(strategy,'fallback'), COALESCE(judgeModel,''), COALESCE(stickyLimit,1), COALESCE(capabilityAutoSwitch,1), createdAt, updatedAt`

func scanCombo(scanner interface{ Scan(...any) error }) (Combo, error) {
	var c Combo
	var modelsJSON string
	var capSwitch int
	if err := scanner.Scan(
		&c.ID, &c.Name, &c.Kind, &modelsJSON, &c.ContextWindow,
		&c.Strategy, &c.JudgeModel, &c.StickyLimit, &capSwitch,
		&c.CreatedAt, &c.UpdatedAt,
	); err != nil {
		return Combo{}, err
	}
	_ = json.Unmarshal([]byte(modelsJSON), &c.Models)
	if c.Models == nil {
		c.Models = []string{}
	}
	if c.Strategy == "" {
		c.Strategy = "fallback"
	}
	if c.StickyLimit <= 0 {
		c.StickyLimit = 1
	}
	c.CapabilityAutoSwitch = capSwitch == 1
	return c, nil
}

func (d *DB) ListCombos() ([]Combo, error) {
	rows, err := d.sqlDB.Query(`SELECT ` + comboColumns + ` FROM combos ORDER BY createdAt ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Combo, 0)
	for rows.Next() {
		c, err := scanCombo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) GetComboByID(id string) (*Combo, error) {
	row := d.sqlDB.QueryRow(`SELECT `+comboColumns+` FROM combos WHERE id = ?`, id)
	c, err := scanCombo(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) GetComboByName(name string) (*Combo, error) {
	row := d.sqlDB.QueryRow(`SELECT `+comboColumns+` FROM combos WHERE name = ?`, name)
	c, err := scanCombo(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) CreateCombo(c Combo) (Combo, error) {
	now := nowISO()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Kind == "" {
		c.Kind = "llm"
	}
	if c.Strategy == "" {
		c.Strategy = "fallback"
	}
	if c.StickyLimit <= 0 {
		c.StickyLimit = 1
	}
	if c.Models == nil {
		c.Models = []string{}
	}
	c.CreatedAt = now
	c.UpdatedAt = now
	modelsJSON, _ := json.Marshal(c.Models)
	_, err := d.sqlDB.Exec(
		`INSERT INTO combos(id, name, kind, models, contextWindow, strategy, judgeModel, stickyLimit, capabilityAutoSwitch, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, strings.TrimSpace(c.Name), c.Kind, string(modelsJSON), c.ContextWindow,
		c.Strategy, c.JudgeModel, c.StickyLimit, boolToInt(c.CapabilityAutoSwitch), c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Combo{}, ErrConflict
		}
		return Combo{}, err
	}
	return c, nil
}

func (d *DB) UpdateCombo(c Combo) (Combo, error) {
	c.UpdatedAt = nowISO()
	if c.Kind == "" {
		c.Kind = "llm"
	}
	if c.Strategy == "" {
		c.Strategy = "fallback"
	}
	if c.StickyLimit <= 0 {
		c.StickyLimit = 1
	}
	if c.Models == nil {
		c.Models = []string{}
	}
	modelsJSON, _ := json.Marshal(c.Models)
	res, err := d.sqlDB.Exec(
		`UPDATE combos SET name = ?, kind = ?, models = ?, contextWindow = ?, strategy = ?, judgeModel = ?, stickyLimit = ?, capabilityAutoSwitch = ?, updatedAt = ? WHERE id = ?`,
		strings.TrimSpace(c.Name), c.Kind, string(modelsJSON), c.ContextWindow,
		c.Strategy, c.JudgeModel, c.StickyLimit, boolToInt(c.CapabilityAutoSwitch), c.UpdatedAt, c.ID,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Combo{}, ErrConflict
		}
		return Combo{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Combo{}, ErrNotFound
	}
	return c, nil
}

func (d *DB) DeleteCombo(id string) error {
	res, err := d.sqlDB.Exec(`DELETE FROM combos WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
