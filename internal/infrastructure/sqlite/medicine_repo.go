package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/google/uuid"
)

// MedicineRepository implements domain.Repository using SQLite.
type MedicineRepository struct {
	db *sql.DB
}

// NewMedicineRepository creates a new SQLite MedicineRepository.
func NewMedicineRepository(db *sql.DB) *MedicineRepository {
	return &MedicineRepository{db: db}
}

type medicineExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (r *MedicineRepository) Create(ctx context.Context, item *domain.Medicine) error {
	return insertMedicine(ctx, r.db, item)
}

// CreateMany inserts an entire set of bottles/packages atomically.
func (r *MedicineRepository) CreateMany(ctx context.Context, items []*domain.Medicine) error {
	if len(items) == 0 { return nil }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return fmt.Errorf("sqlite: begin medicine package batch: %w", err) }
	for _, item := range items {
		if err := insertMedicine(ctx, tx, item); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("sqlite: insert medicine package: %w", err)
		}
	}
	if err := tx.Commit(); err != nil { return fmt.Errorf("sqlite: commit medicine package batch: %w", err) }
	return nil
}

func insertMedicine(ctx context.Context, exec medicineExecer, item *domain.Medicine) error {
	if item.ID == "" { item.ID = "med_" + uuid.New().String() }
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() { item.CreatedAt = now }
	item.UpdatedAt = now
	if item.PackageNumber <= 0 { item.PackageNumber = 1 }
	if item.PackageTotal <= 0 { item.PackageTotal = 1 }

	coldChainInt := 0
	if item.RequiresColdChain { coldChainInt = 1 }
	rxInt := 0
	if item.PrescriptionRequired { rxInt = 1 }

	query := `
		INSERT INTO medicines (
			id, name, active_ingredient, dosage, form,
			aic, barcode, lot_number, package_group_id, package_number, package_total,
			expiration_date, pao_days, opened_at, effective_expiration_date, location,
			requires_cold_chain, quantity, unit, min_threshold,
			prescription_required, notes, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := exec.ExecContext(ctx, query,
		item.ID, item.Name, item.ActiveIngredient, item.Dosage, item.Form,
		item.AIC, item.Barcode, item.LotNumber, item.PackageGroupID, item.PackageNumber, item.PackageTotal,
		item.ExpirationDate, item.PaoDays, item.OpenedAt, item.EffectiveExpirationDate, string(item.Location),
		coldChainInt, item.Quantity, string(item.Unit), item.MinThreshold,
		rxInt, item.Notes, item.CreatedAt.Format(time.RFC3339), item.UpdatedAt.Format(time.RFC3339),
	)
	return err
}

func (r *MedicineRepository) GetByID(ctx context.Context, id string) (*domain.Medicine, error) {
	query := `
		SELECT id, name, active_ingredient, dosage, form,
		       aic, barcode, lot_number, package_group_id, package_number, package_total,
		       expiration_date, pao_days, opened_at, effective_expiration_date, location,
		       requires_cold_chain, quantity, unit, min_threshold,
		       prescription_required, notes, created_at, updated_at
		FROM medicines
		WHERE id = ?
	`
	row := r.db.QueryRowContext(ctx, query, id)
	return r.scanMedicine(row)
}

func (r *MedicineRepository) Update(ctx context.Context, item *domain.Medicine) error {
	item.UpdatedAt = time.Now().UTC()

	coldChainInt := 0
	if item.RequiresColdChain {
		coldChainInt = 1
	}
	rxInt := 0
	if item.PrescriptionRequired {
		rxInt = 1
	}

	query := `
		UPDATE medicines SET
			name = ?, active_ingredient = ?, dosage = ?, form = ?,
			aic = ?, barcode = ?, lot_number = ?, package_group_id = ?, package_number = ?, package_total = ?,
			expiration_date = ?, pao_days = ?, opened_at = ?, effective_expiration_date = ?, location = ?,
			requires_cold_chain = ?, quantity = ?, unit = ?, min_threshold = ?,
			prescription_required = ?, notes = ?, updated_at = ?
		WHERE id = ?
	`

	res, err := r.db.ExecContext(ctx, query,
		item.Name,
		item.ActiveIngredient,
		item.Dosage,
		item.Form,
		item.AIC,
		item.Barcode,
		item.LotNumber,
		item.PackageGroupID,
		item.PackageNumber,
		item.PackageTotal,
		item.ExpirationDate,
		item.PaoDays,
		item.OpenedAt,
		item.EffectiveExpirationDate,
		string(item.Location),
		coldChainInt,
		item.Quantity,
		string(item.Unit),
		item.MinThreshold,
		rxInt,
		item.Notes,
		item.UpdatedAt.Format(time.RFC3339),
		item.ID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrMedicineNotFound
	}
	return nil
}

func (r *MedicineRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM medicines WHERE id = ?`
	res, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrMedicineNotFound
	}
	return nil
}

func medicineListWhere(filter domain.Filter) (string, []any) {
	var where strings.Builder
	var args []any
	where.WriteString(" WHERE 1=1")

	if filter.Location != "" {
		where.WriteString(" AND location = ?")
		args = append(args, string(filter.Location))
	}
	if filter.Search != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(filter.Search)) + "%"
		where.WriteString(" AND (LOWER(name) LIKE ? OR LOWER(active_ingredient) LIKE ? OR aic LIKE ? OR barcode LIKE ? OR LOWER(COALESCE(lot_number, '')) LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}
	if filter.ColdChain != nil {
		if *filter.ColdChain {
			where.WriteString(" AND requires_cold_chain = 1")
		} else {
			where.WriteString(" AND requires_cold_chain = 0")
		}
	}
	if filter.LowStock != nil && *filter.LowStock {
		where.WriteString(" AND min_threshold > 0 AND quantity <= min_threshold")
	}

	nowStr := time.Now().UTC().Format("2006-01-02")
	if filter.IsExpired != nil && *filter.IsExpired {
		where.WriteString(" AND effective_expiration_date < ?")
		args = append(args, nowStr)
	}
	if filter.ExpiringDays != nil && *filter.ExpiringDays > 0 {
		targetDate := time.Now().UTC().AddDate(0, 0, *filter.ExpiringDays).Format("2006-01-02")
		where.WriteString(" AND effective_expiration_date >= ? AND effective_expiration_date <= ?")
		args = append(args, nowStr, targetDate)
	}
	return where.String(), args
}

func (r *MedicineRepository) List(ctx context.Context, filter domain.Filter) ([]*domain.Medicine, error) {
	items, _, err := r.list(ctx, filter, 0, 0, false)
	return items, err
}

// ListPage counts and loads only the requested page using the same SQL filters.
func (r *MedicineRepository) ListPage(ctx context.Context, filter domain.Filter, limit, offset int) ([]*domain.Medicine, int, error) {
	return r.list(ctx, filter, limit, offset, true)
}

func (r *MedicineRepository) list(ctx context.Context, filter domain.Filter, limit, offset int, paged bool) ([]*domain.Medicine, int, error) {
	where, args := medicineListWhere(filter)
	total := 0
	if paged {
		if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM medicines"+where, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("sqlite: count medicines failed: %w", err)
		}
		if limit != 10 && limit != 25 && limit != 100 {
			limit = 25
		}
		if offset < 0 {
			offset = 0
		}
	}

	query := `
		SELECT id, name, active_ingredient, dosage, form,
		       aic, barcode, lot_number, package_group_id, package_number, package_total,
		       expiration_date, pao_days, opened_at, effective_expiration_date, location,
		       requires_cold_chain, quantity, unit, min_threshold,
		       prescription_required, notes, created_at, updated_at
		FROM medicines` + where + " ORDER BY effective_expiration_date ASC, name COLLATE NOCASE ASC, id ASC"
	queryArgs := append([]any{}, args...)
	if paged {
		query += " LIMIT ? OFFSET ?"
		queryArgs = append(queryArgs, limit, offset)
	}

	rows, err := r.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("sqlite: list medicines failed: %w", err)
	}
	defer rows.Close()

	items := make([]*domain.Medicine, 0)
	for rows.Next() {
		m, scanErr := r.scanMedicineRow(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("sqlite: scan medicine failed: %w", scanErr)
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if !paged {
		total = len(items)
	}
	return items, total, nil
}

// GetStats computes dashboard totals directly in SQLite without loading the inventory.
func (r *MedicineRepository) GetStats(ctx context.Context) (domain.Stats, error) {
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	in30Days := now.AddDate(0, 0, 30).Format("2006-01-02")
	var stats domain.Stats
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN effective_expiration_date < ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN effective_expiration_date >= ? AND effective_expiration_date <= ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN requires_cold_chain = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN min_threshold > 0 AND quantity <= min_threshold THEN 1 ELSE 0 END), 0)
		FROM medicines
	`, today, today, in30Days).Scan(&stats.Total, &stats.Expired, &stats.Expiring, &stats.ColdChain, &stats.LowStock)
	if err != nil {
		return domain.Stats{}, fmt.Errorf("sqlite: get medicine stats failed: %w", err)
	}
	return stats, nil
}

func (r *MedicineRepository) scanMedicine(s scanner) (*domain.Medicine, error) {
	return r.scanMedicineRow(s)
}

func (r *MedicineRepository) scanMedicineRow(s scanner) (*domain.Medicine, error) {
	var m domain.Medicine
	var activeIngredient, dosage, form, aic, barcode, lotNumber, openedAt, notes sql.NullString
	var packageGroupID string
	var packageNumber, packageTotal, coldChainInt, rxInt int
	var locStr, unitStr string
	var createdAtStr, updatedAtStr string

	err := s.Scan(
		&m.ID,
		&m.Name,
		&activeIngredient,
		&dosage,
		&form,
		&aic,
		&barcode,
		&lotNumber,
		&packageGroupID,
		&packageNumber,
		&packageTotal,
		&m.ExpirationDate,
		&m.PaoDays,
		&openedAt,
		&m.EffectiveExpirationDate,
		&locStr,
		&coldChainInt,
		&m.Quantity,
		&unitStr,
		&m.MinThreshold,
		&rxInt,
		&notes,
		&createdAtStr,
		&updatedAtStr,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrMedicineNotFound
		}
		return nil, err
	}

	m.ActiveIngredient = activeIngredient.String
	m.Dosage = dosage.String
	m.Form = form.String
	m.AIC = aic.String
	m.Barcode = barcode.String
	m.LotNumber = lotNumber.String
	m.PackageGroupID = packageGroupID
	m.PackageNumber = packageNumber
	m.PackageTotal = packageTotal
	if openedAt.Valid && openedAt.String != "" {
		val := openedAt.String
		m.OpenedAt = &val
	}
	m.Notes = notes.String
	m.Location = domain.Location(locStr)
	m.RequiresColdChain = (coldChainInt == 1)
	m.Unit = domain.Unit(unitStr)
	m.PrescriptionRequired = (rxInt == 1)

	if t, err := time.Parse(time.RFC3339, createdAtStr); err == nil {
		m.CreatedAt = t
	} else if t, err := time.Parse("2006-01-02 15:04:05", createdAtStr); err == nil {
		m.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339, updatedAtStr); err == nil {
		m.UpdatedAt = t
	} else if t, err := time.Parse("2006-01-02 15:04:05", updatedAtStr); err == nil {
		m.UpdatedAt = t
	}

	return &m, nil
}


// GetPAODays returns a remembered after-opening lifetime for a normalized medicine name.
func (r *MedicineRepository) GetPAODays(ctx context.Context, nameKey string) (int, bool, error) {
	var days int
	err := r.db.QueryRowContext(ctx,
		`SELECT pao_days FROM medicine_pao_defaults WHERE name_key = ?`, nameKey,
	).Scan(&days)
	if errors.Is(err, sql.ErrNoRows) { return 0, false, nil }
	if err != nil { return 0, false, fmt.Errorf("sqlite: load medicine PAO default: %w", err) }
	return days, true, nil
}

// SavePAODays remembers an explicitly selected PAO duration for future packages.
func (r *MedicineRepository) SavePAODays(ctx context.Context, nameKey, displayName string, days int) error {
	if nameKey == "" || days < 0 { return fmt.Errorf("sqlite: invalid medicine PAO default") }
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO medicine_pao_defaults (name_key, display_name, pao_days, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(name_key) DO UPDATE SET
			display_name = excluded.display_name,
			pao_days = excluded.pao_days,
			updated_at = excluded.updated_at
	`, nameKey, strings.TrimSpace(displayName), days, time.Now().UTC().Format(time.RFC3339))
	if err != nil { return fmt.Errorf("sqlite: save medicine PAO default: %w", err) }
	return nil
}
