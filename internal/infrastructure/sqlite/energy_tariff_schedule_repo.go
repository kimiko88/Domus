// Package sqlite persists source-backed daily energy tariff curves.
package sqlite

import (
    "context"
    "database/sql"
    "fmt"
    "time"
)

// EnergyTariffScheduleRepository stores complete provider-imported hourly curves.
type EnergyTariffScheduleRepository struct { db *sql.DB }

func NewEnergyTariffScheduleRepository(db *sql.DB) *EnergyTariffScheduleRepository {
    return &EnergyTariffScheduleRepository{db:db}
}

func (r *EnergyTariffScheduleRepository) Get(ctx context.Context, date string) ([]byte,error) {
    var payload []byte
    err:=r.db.QueryRowContext(ctx,`SELECT schedule_json FROM energy_tariff_schedules WHERE schedule_date = ?`,date).Scan(&payload)
    if err!=nil { return nil,err }
    return payload,nil
}

func (r *EnergyTariffScheduleRepository) Save(ctx context.Context, date, source string, payload []byte) error {
    if len(payload)==0 || date=="" || source=="" { return fmt.Errorf("energy tariff store: date, source and payload are required") }
    _,err:=r.db.ExecContext(ctx,`
        INSERT INTO energy_tariff_schedules(schedule_date,source,schedule_json,updated_at)
        VALUES(?,?,?,?)
        ON CONFLICT(schedule_date) DO UPDATE SET
          source=excluded.source,
          schedule_json=excluded.schedule_json,
          updated_at=excluded.updated_at
    `,date,source,payload,time.Now().UTC().Format(time.RFC3339Nano))
    if err!=nil { return fmt.Errorf("energy tariff store: save schedule: %w",err) }
    return nil
}
