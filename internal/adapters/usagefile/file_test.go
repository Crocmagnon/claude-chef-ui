package usagefile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Crocmagnon/claude-chef-ui/internal/domain/usage"
)

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func write(t *testing.T, content string) *File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rate-limits.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	f := New(path)
	f.now = func() time.Time { return now }
	return f
}

func window(percent float64, resets time.Time) string {
	return fmt.Sprintf(`{"used_percentage": %v, "resets_at": %d}`, percent, resets.Unix())
}

func TestReadBothWindows(t *testing.T) {
	five, seven := now.Add(2*time.Hour), now.Add(48*time.Hour)
	f := write(t, fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s, "seven_day": %s}}`,
		now.Add(-time.Minute).Unix(), window(42.5, five), window(7, seven)))
	got, err := f.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.FiveHour == nil || got.FiveHour.UsedPercent != 42.5 || !got.FiveHour.ResetsAt.Equal(five) {
		t.Errorf("five_hour = %+v", got.FiveHour)
	}
	if got.SevenDay == nil || got.SevenDay.UsedPercent != 7 || !got.SevenDay.ResetsAt.Equal(seven) {
		t.Errorf("seven_day = %+v", got.SevenDay)
	}
	if want := now.Add(-time.Minute); !got.WrittenAt.Equal(want) {
		t.Errorf("WrittenAt = %v, want %v", got.WrittenAt, want)
	}
}

func TestReadMissingWindow(t *testing.T) {
	f := write(t, fmt.Sprintf(`{"written_at": %d, "rate_limits": {"seven_day": %s}}`,
		now.Unix(), window(7, now.Add(time.Hour))))
	got, err := f.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.FiveHour != nil {
		t.Errorf("FiveHour = %+v, want nil", got.FiveHour)
	}
	if got.SevenDay == nil {
		t.Error("SevenDay nil")
	}
}

func TestReadNoFile(t *testing.T) {
	f := New(filepath.Join(t.TempDir(), "absent.json"))
	if _, err := f.Read(context.Background()); !errors.Is(err, usage.ErrNoUsage) {
		t.Errorf("err = %v, want ErrNoUsage", err)
	}
}

func TestReadExpiredWindow(t *testing.T) {
	f := write(t, fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s, "seven_day": %s}}`,
		now.Unix(), window(90, now.Add(-time.Minute)), window(7, now.Add(time.Hour))))
	got, err := f.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.FiveHour != nil {
		t.Errorf("FiveHour = %+v, want nil (expirée)", got.FiveHour)
	}
	if got.SevenDay == nil {
		t.Error("SevenDay nil")
	}
}

func TestReadNoValidWindow(t *testing.T) {
	for name, content := range map[string]string{
		"sans rate_limits": fmt.Sprintf(`{"written_at": %d}`, now.Unix()),
		"rate_limits vide": fmt.Sprintf(`{"written_at": %d, "rate_limits": {}}`, now.Unix()),
		"tout expiré": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s}}`,
			now.Unix(), window(1, now.Add(-time.Hour))),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := write(t, content).Read(context.Background()); !errors.Is(err, usage.ErrNoUsage) {
				t.Errorf("err = %v, want ErrNoUsage", err)
			}
		})
	}
}

func TestReadInvalidJSON(t *testing.T) {
	_, err := write(t, "pas du json").Read(context.Background())
	if err == nil || errors.Is(err, usage.ErrNoUsage) {
		t.Errorf("err = %v, want une erreur ordinaire", err)
	}
}

func TestReadMissingWrittenAt(t *testing.T) {
	w := window(7, now.Add(time.Hour))
	for name, content := range map[string]string{
		"absent":   fmt.Sprintf(`{"rate_limits": {"five_hour": %s}}`, w),
		"fraction": fmt.Sprintf(`{"written_at": 0.5, "rate_limits": {"five_hour": %s}}`, w),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := write(t, content).Read(context.Background())
			if err == nil || errors.Is(err, usage.ErrNoUsage) {
				t.Errorf("err = %v, want une erreur ordinaire", err)
			}
		})
	}
}

func TestReadImplausibleEpochs(t *testing.T) {
	ok := window(7, now.Add(time.Hour))
	for name, content := range map[string]string{
		"written_at dans le futur": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s}}`,
			now.Add(6*time.Minute).Unix(), ok),
		"written_at en millisecondes": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s}}`,
			now.UnixMilli(), ok),
		"resets_at trop lointain": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s}}`,
			now.Unix(), window(7, now.Add(9*24*time.Hour))),
		"written_at absurde": fmt.Sprintf(`{"written_at": 1e300, "rate_limits": {"five_hour": %s}}`, ok),
		"resets_at absurde": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": {"used_percentage": 7, "resets_at": 1e300}}}`,
			now.Unix()),
		"resets_at en millisecondes": fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": {"used_percentage": 7, "resets_at": %d}}}`,
			now.Unix(), now.Add(time.Hour).UnixMilli()),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := write(t, content).Read(context.Background())
			if err == nil || errors.Is(err, usage.ErrNoUsage) {
				t.Errorf("err = %v, want une erreur ordinaire", err)
			}
		})
	}
}

func TestReadPlausibleLimits(t *testing.T) {
	f := write(t, fmt.Sprintf(`{"written_at": %d, "rate_limits": {"five_hour": %s}}`,
		now.Add(4*time.Minute).Unix(), window(7, now.Add(7*24*time.Hour))))
	if _, err := f.Read(context.Background()); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestReadFloatEpochs(t *testing.T) {
	f := write(t, fmt.Sprintf(`{"written_at": %d.5, "rate_limits": {"five_hour": {"used_percentage": 7, "resets_at": %d.0}}}`,
		now.Add(-time.Minute).Unix(), now.Add(time.Hour).Unix()))
	got, err := f.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Add(-time.Minute); !got.WrittenAt.Equal(want) {
		t.Errorf("WrittenAt = %v, want %v", got.WrittenAt, want)
	}
	if want := now.Add(time.Hour); !got.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("ResetsAt = %v, want %v", got.FiveHour.ResetsAt, want)
	}
}
