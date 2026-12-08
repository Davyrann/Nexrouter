package storage

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrVoucherExhausted = errors.New("voucher exhausted")
	ErrVoucherInactive  = errors.New("voucher inactive")
	ErrAlreadyClaimed   = errors.New("already claimed")
)

const voucherColumns = `id, code, COALESCE(name,''), COALESCE(description,''), tokenLimit, COALESCE(allowedModels,'*'), rpmLimit, tpmLimit, expiresInDays, maxUses, usedCount, isBansos, isActive, createdAt, updatedAt`

func scanVoucher(scanner interface{ Scan(...any) error }) (Voucher, error) {
	var v Voucher
	var isBansos, isActive int
	if err := scanner.Scan(
		&v.ID, &v.Code, &v.Name, &v.Description, &v.TokenLimit, &v.AllowedModels,
		&v.RPMLimit, &v.TPMLimit, &v.ExpiresInDays, &v.MaxUses, &v.UsedCount,
		&isBansos, &isActive, &v.CreatedAt, &v.UpdatedAt,
	); err != nil {
		return Voucher{}, err
	}
	v.IsBansos = isBansos == 1
	v.IsActive = isActive == 1
	return v, nil
}

func (d *DB) ListVouchers() ([]Voucher, error) {
	rows, err := d.sqlDB.Query(`SELECT ` + voucherColumns + ` FROM vouchers ORDER BY createdAt DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Voucher, 0)
	for rows.Next() {
		v, err := scanVoucher(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *DB) ListActivePublicVouchers() ([]Voucher, error) {
	rows, err := d.sqlDB.Query(`SELECT ` + voucherColumns + ` FROM vouchers WHERE isActive = 1 AND (maxUses = 0 OR usedCount < maxUses) ORDER BY isBansos DESC, createdAt DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Voucher, 0)
	for rows.Next() {
		v, err := scanVoucher(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *DB) GetVoucherByID(id string) (*Voucher, error) {
	row := d.sqlDB.QueryRow(`SELECT `+voucherColumns+` FROM vouchers WHERE id = ?`, id)
	v, err := scanVoucher(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (d *DB) GetVoucherByCode(code string) (*Voucher, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	row := d.sqlDB.QueryRow(`SELECT `+voucherColumns+` FROM vouchers WHERE UPPER(code) = ?`, norm)
	v, err := scanVoucher(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (d *DB) CreateVoucher(v Voucher) (Voucher, error) {
	now := nowISO()
	if v.ID == "" {
		v.ID = uuid.NewString()
	}
	v.Code = strings.ToUpper(strings.TrimSpace(v.Code))
	if v.Code == "" {
		v.Code = "NR-" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:6])
	}
	if v.Name == "" {
		v.Name = v.Code
	}
	if v.AllowedModels == "" {
		v.AllowedModels = "*"
	}
	if v.TokenLimit <= 0 {
		v.TokenLimit = 100000
	}
	if v.ExpiresInDays <= 0 {
		v.ExpiresInDays = 30
	}
	if v.MaxUses < 0 {
		v.MaxUses = 1
	}
	v.CreatedAt = now
	v.UpdatedAt = now
	_, err := d.sqlDB.Exec(
		`INSERT INTO vouchers(id, code, name, description, tokenLimit, allowedModels, rpmLimit, tpmLimit, expiresInDays, maxUses, usedCount, isBansos, isActive, createdAt, updatedAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
		v.ID, v.Code, v.Name, v.Description, v.TokenLimit, v.AllowedModels,
		v.RPMLimit, v.TPMLimit, v.ExpiresInDays, v.MaxUses, boolToInt(v.IsBansos), boolToInt(v.IsActive),
		v.CreatedAt, v.UpdatedAt,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Voucher{}, ErrConflict
		}
		return Voucher{}, err
	}
	return v, nil
}

func (d *DB) UpdateVoucher(v Voucher) (Voucher, error) {
	v.UpdatedAt = nowISO()
	v.Code = strings.ToUpper(strings.TrimSpace(v.Code))
	res, err := d.sqlDB.Exec(
		`UPDATE vouchers SET code = ?, name = ?, description = ?, tokenLimit = ?, allowedModels = ?, rpmLimit = ?, tpmLimit = ?, expiresInDays = ?, maxUses = ?, isBansos = ?, isActive = ?, updatedAt = ? WHERE id = ?`,
		v.Code, v.Name, v.Description, v.TokenLimit, v.AllowedModels,
		v.RPMLimit, v.TPMLimit, v.ExpiresInDays, v.MaxUses, boolToInt(v.IsBansos), boolToInt(v.IsActive),
		v.UpdatedAt, v.ID,
	)
	if err != nil {
		return Voucher{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Voucher{}, ErrNotFound
	}
	return v, nil
}

func (d *DB) DeleteVoucher(id string) error {
	_, _ = d.sqlDB.Exec(`DELETE FROM voucherClaims WHERE voucherId = ?`, id)
	res, err := d.sqlDB.Exec(`DELETE FROM vouchers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) ListVoucherClaims(voucherID string, limit int) ([]VoucherClaim, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT id, voucherId, voucherCode, apiKeyId, apiKey, COALESCE(clientIp,''), COALESCE(deviceFp,''), COALESCE(hardwareFp,''), claimedAt FROM voucherClaims`
	var args []any
	if voucherID != "" {
		query += ` WHERE voucherId = ?`
		args = append(args, voucherID)
	}
	query += ` ORDER BY claimedAt DESC LIMIT ?`
	args = append(args, limit)

	rows, err := d.sqlDB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]VoucherClaim, 0)
	for rows.Next() {
		var c VoucherClaim
		if err := rows.Scan(&c.ID, &c.VoucherID, &c.VoucherCode, &c.APIKeyID, &c.APIKeyRaw, &c.ClientIP, &c.DeviceFP, &c.HardwareFP, &c.ClaimedAt); err != nil {
			return nil, err
		}
		c.APIKeyMasked = MaskSecret(c.APIKeyRaw)
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountRecentVoucherClaims counts claims by IP or device fingerprint within the last window (e.g. 24h).
func (d *DB) CountRecentVoucherClaims(clientIP, deviceFp string, window time.Duration) (int, error) {
	cutoff := time.Now().UTC().Add(-window).Format(time.RFC3339Nano)
	var count int
	if deviceFp != "" {
		err := d.sqlDB.QueryRow(
			`SELECT COUNT(*) FROM voucherClaims WHERE claimedAt >= ? AND (clientIp = ? OR (deviceFp != '' AND deviceFp = ?))`,
			cutoff, clientIP, deviceFp,
		).Scan(&count)
		return count, err
	}
	err := d.sqlDB.QueryRow(
		`SELECT COUNT(*) FROM voucherClaims WHERE claimedAt >= ? AND clientIp = ?`,
		cutoff, clientIP,
	).Scan(&count)
	return count, err
}

// HasClaimedVoucher checks whether this IP or device already redeemed a given voucher.
func (d *DB) HasClaimedVoucher(voucherID, clientIP, deviceFp string) (bool, error) {
	var exists int
	var err error
	if deviceFp != "" {
		err = d.sqlDB.QueryRow(
			`SELECT 1 FROM voucherClaims WHERE voucherId = ? AND (clientIp = ? OR (deviceFp != '' AND deviceFp = ?)) LIMIT 1`,
			voucherID, clientIP, deviceFp,
		).Scan(&exists)
	} else {
		err = d.sqlDB.QueryRow(
			`SELECT 1 FROM voucherClaims WHERE voucherId = ? AND clientIp = ? LIMIT 1`,
			voucherID, clientIP,
		).Scan(&exists)
	}
	if err == sql.ErrNoRows {
		return false, nil
	}
	return exists == 1, err
}

// RecordVoucherClaim atomically validates remaining voucher capacity, increments usedCount,
// and inserts the voucherClaims audit record.
func (d *DB) RecordVoucherClaim(voucherID string, claim VoucherClaim) (VoucherClaim, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	tx, err := d.sqlDB.Begin()
	if err != nil {
		return VoucherClaim{}, err
	}
	defer tx.Rollback()

	var isActive, maxUses, usedCount int
	var code string
	err = tx.QueryRow(`SELECT code, isActive, maxUses, usedCount FROM vouchers WHERE id = ?`, voucherID).Scan(&code, &isActive, &maxUses, &usedCount)
	if err == sql.ErrNoRows {
		return VoucherClaim{}, ErrNotFound
	}
	if err != nil {
		return VoucherClaim{}, err
	}
	if isActive != 1 {
		return VoucherClaim{}, ErrVoucherInactive
	}
	if maxUses > 0 && usedCount >= maxUses {
		return VoucherClaim{}, ErrVoucherExhausted
	}

	if _, err := tx.Exec(`UPDATE vouchers SET usedCount = usedCount + 1, updatedAt = ? WHERE id = ?`, nowISO(), voucherID); err != nil {
		return VoucherClaim{}, err
	}

	if claim.ID == "" {
		claim.ID = uuid.NewString()
	}
	claim.VoucherID = voucherID
	claim.VoucherCode = code
	if claim.ClaimedAt == "" {
		claim.ClaimedAt = nowISO()
	}
	claim.APIKeyMasked = MaskSecret(claim.APIKeyRaw)

	if _, err := tx.Exec(
		`INSERT INTO voucherClaims(id, voucherId, voucherCode, apiKeyId, apiKey, clientIp, deviceFp, hardwareFp, claimedAt) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		claim.ID, claim.VoucherID, claim.VoucherCode, claim.APIKeyID, claim.APIKeyRaw,
		claim.ClientIP, claim.DeviceFP, claim.HardwareFP, claim.ClaimedAt,
	); err != nil {
		return VoucherClaim{}, err
	}

	if err := tx.Commit(); err != nil {
		return VoucherClaim{}, err
	}
	return claim, nil
}
