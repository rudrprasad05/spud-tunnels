package database

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/spud/spudshell/internal/management"
)

// TelemetryStore is the small persistence boundary shared by the control
// plane and management API. Raw telemetry is retained alongside the indexed
// current values so the schema can grow without coupling the API to storage.
type TelemetryStore interface {
	SaveTelemetry(context.Context, string, string, management.Telemetry, time.Time) error
	LatestTelemetry(context.Context, string, string) (*management.Telemetry, error)
	History(context.Context, string, string, time.Time, time.Time, time.Duration) ([]MetricPoint, error)
}

type MetricPoint struct {
	Timestamp             time.Time `json:"timestamp"`
	CPUUsagePercent       *float64  `json:"cpuUsagePercent"`
	CPUFrequencyMHz       *float64  `json:"cpuFrequencyMHz"`
	MemoryUsedBytes       *uint64   `json:"memoryUsedBytes"`
	MemoryAvailableBytes  *uint64   `json:"memoryAvailableBytes"`
	MemoryUsagePercent    *float64  `json:"memoryUsagePercent"`
	StorageUsedBytes      *uint64   `json:"storageUsedBytes"`
	StorageAvailableBytes *uint64   `json:"storageAvailableBytes"`
	StorageUsagePercent   *float64  `json:"storageUsagePercent"`
	CPUTemperatureCelsius *float64  `json:"cpuTemperatureCelsius"`
	FanRPM                *float64  `json:"fanRpm"`
}

func (c *Client) SaveTelemetry(ctx context.Context, networkID, deviceID string, value management.Telemetry, receivedAt time.Time) error {
	if c == nil || c.Pool == nil {
		return errors.New("database is not configured")
	}
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var storageUsed, storageAvailable uint64
	var storageUsage float64
	if volume := primaryStorage(value.Storage); volume != nil {
		storageUsed, storageAvailable, storageUsage = volume.UsedBytes, volume.AvailableBytes, volume.UsagePercent
	}
	var cpuTemp *float64
	if sensor := primaryTemperature(value.Temperatures); sensor != nil {
		cpuTemp = &sensor.ValueCelsius
	}
	var fanRPM *float64
	if len(value.Fans) > 0 {
		fanRPM = &value.Fans[0].RPM
	}
	interval := c.TelemetrySampleInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	_, err = c.Pool.Exec(ctx, `
		INSERT INTO device_latest_telemetry (network_id, device_id, received_at, telemetry)
		VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT (network_id, device_id) DO UPDATE SET received_at = EXCLUDED.received_at, telemetry = EXCLUDED.telemetry,
		  updated_at = CURRENT_TIMESTAMP`, networkID, deviceID, receivedAt.UTC(), string(payload))
	if err != nil {
		return err
	}
	_, err = c.Pool.Exec(ctx, `
		INSERT INTO device_metric_samples (
			network_id, device_id, recorded_at, cpu_usage_percent, cpu_frequency_mhz,
			memory_used_bytes, memory_available_bytes, memory_usage_percent,
			storage_used_bytes, storage_available_bytes, storage_usage_percent,
			cpu_temperature_celsius, fan_rpm, telemetry
		)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb
		WHERE NOT EXISTS (
			SELECT 1 FROM device_metric_samples
			WHERE network_id = $1 AND device_id = $2 AND recorded_at > $3 - $15::interval
		)`, networkID, deviceID, receivedAt.UTC(), value.CPU.UsagePercent, value.CPU.CurrentFrequencyMHz,
		value.Memory.UsedBytes, value.Memory.AvailableBytes, value.Memory.UsagePercent,
		storageUsed, storageAvailable, storageUsage, cpuTemp, fanRPM, string(payload), interval.String())
	if err != nil {
		return err
	}
	retention := c.TelemetryRetentionDays
	if retention <= 0 {
		retention = 30
	}
	_, err = c.Pool.Exec(ctx, `DELETE FROM device_metric_samples WHERE network_id=$1 AND device_id=$2 AND recorded_at < $3`, networkID, deviceID, receivedAt.UTC().Add(-time.Duration(retention)*24*time.Hour))
	return err
}

func (c *Client) LatestTelemetry(ctx context.Context, networkID, deviceID string) (*management.Telemetry, error) {
	if c == nil || c.Pool == nil {
		return nil, errors.New("database is not configured")
	}
	var raw []byte
	var receivedAt time.Time
	err := c.Pool.QueryRow(ctx, `SELECT telemetry, received_at FROM device_latest_telemetry WHERE network_id=$1 AND device_id=$2`, networkID, deviceID).Scan(&raw, &receivedAt)
	if err != nil {
		return nil, err
	}
	var value management.Telemetry
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, errors.New("stored telemetry is corrupt")
	}
	return &value, nil
}

func (c *Client) History(ctx context.Context, networkID, deviceID string, from, to time.Time, resolution time.Duration) ([]MetricPoint, error) {
	if c == nil || c.Pool == nil {
		return nil, errors.New("database is not configured")
	}
	if resolution <= 0 {
		resolution = 30 * time.Second
	}
	interval := resolution.String()
	rows, err := c.Pool.Query(ctx, `
		SELECT date_bin($5::interval, recorded_at, TIMESTAMPTZ 'epoch') AS bucket,
		       avg(cpu_usage_percent), avg(cpu_frequency_mhz), avg(memory_used_bytes),
		       avg(memory_usage_percent), avg(storage_used_bytes), avg(storage_available_bytes),
		       avg(storage_usage_percent), avg(cpu_temperature_celsius), avg(fan_rpm)
		FROM device_metric_samples
		WHERE network_id=$1 AND device_id=$2 AND recorded_at >= $3 AND recorded_at <= $4
		GROUP BY bucket ORDER BY bucket`, networkID, deviceID, from.UTC(), to.UTC(), interval)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := make([]MetricPoint, 0)
	for rows.Next() {
		var point MetricPoint
		var memoryUsed, memoryAvailable, storageUsed, storageAvailable *float64
		if err := rows.Scan(&point.Timestamp, &point.CPUUsagePercent, &point.CPUFrequencyMHz, &memoryUsed,
			&point.MemoryUsagePercent, &storageUsed, &storageAvailable, &point.StorageUsagePercent,
			&point.CPUTemperatureCelsius, &point.FanRPM); err != nil {
			return nil, err
		}
		point.MemoryUsedBytes = floatPointerToUint(memoryUsed)
		point.MemoryAvailableBytes = floatPointerToUint(memoryAvailable)
		point.StorageUsedBytes = floatPointerToUint(storageUsed)
		point.StorageAvailableBytes = floatPointerToUint(storageAvailable)
		points = append(points, point)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return points, nil
}

func floatPointerToUint(value *float64) *uint64 {
	if value == nil {
		return nil
	}
	converted := uint64(*value)
	return &converted
}

func primaryStorage(values []management.StorageVolume) *management.StorageVolume {
	for i := range values {
		if values[i].MountPoint == "/" {
			return &values[i]
		}
	}
	if len(values) > 0 {
		return &values[0]
	}
	return nil
}

func primaryTemperature(values []management.TemperatureSensor) *management.TemperatureSensor {
	for i := range values {
		name := values[i].Name
		if name == "" || containsFold(name, "cpu") || containsFold(name, "package") || containsFold(name, "core") {
			return &values[i]
		}
	}
	return nil
}

func containsFold(value, part string) bool {
	// Avoid pulling string normalization into the telemetry API's public model.
	for i := 0; i+len(part) <= len(value); i++ {
		match := true
		for j := range part {
			left, right := value[i+j], part[j]
			if left >= 'A' && left <= 'Z' {
				left += 'a' - 'A'
			}
			if right >= 'A' && right <= 'Z' {
				right += 'a' - 'A'
			}
			if left != right {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
