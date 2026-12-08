package cli

import (
	"fmt"
	"sync"
	"time"
)

// paris : cmd/chef-board embarque time/tzdata, la recherche ne dépend donc pas de l'hôte.
var paris = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err)
	}
	return loc
})

// parseDate lit une date RFC 3339, ou AAAA-MM-JJ à l'heure hour de Paris ; le résultat est en UTC.
func parseDate(s string, hour int) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	d, err := time.ParseInLocation("2006-01-02", s, paris())
	if err != nil {
		return time.Time{}, fmt.Errorf("date illisible : %q (RFC 3339, ou AAAA-MM-JJ)", s)
	}
	return d.Add(time.Duration(hour) * time.Hour).UTC(), nil
}

// parseAt lit un --at. Une date sans heure vaut midi à Paris, mais celle d'aujourd'hui, avant
// midi, vaut maintenant : le service refuse une date après maintenant.
func parseAt(s string, now time.Time) (time.Time, error) {
	t, err := parseDate(s, 12)
	if err != nil {
		return time.Time{}, err
	}
	_, dateOnly := time.ParseInLocation(time.DateOnly, s, paris())
	if dateOnly == nil && t.After(now) && t.In(paris()).Format(time.DateOnly) == now.In(paris()).Format(time.DateOnly) {
		return now, nil
	}
	return t, nil
}
