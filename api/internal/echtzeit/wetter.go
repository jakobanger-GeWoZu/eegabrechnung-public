package echtzeit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Wetterquelle liefert Stundenwerte für einen Standort. Austauschbar, damit Tests
// und spätere andere Dienste ohne Open-Meteo auskommen.
type Wetterquelle interface {
	// Archiv: gemessene/nachberechnete Werte für [von, bis] (Kalendertage, UTC).
	Archiv(ctx context.Context, lat, lon float64, von, bis time.Time) ([]Wetter, error)
	// Vorhersage: die letzten vergangeneTage und die nächsten Tage.
	Vorhersage(ctx context.Context, lat, lon float64, vergangeneTage, kommendeTage int) ([]Wetter, error)
	// Ort sucht Koordinaten zu einem Ortsnamen in Österreich.
	Ort(ctx context.Context, name string) (lat, lon float64, err error)
}

// OpenMeteo ruft den freien Wetterdienst open-meteo.com ab. Die Adressen lassen
// sich überschreiben (ECHTZEIT_WETTER_URL, _ARCHIV_URL, _ORT_URL).
type OpenMeteo struct {
	VorhersageURL string
	ArchivURL     string
	OrtURL        string
	Client        *http.Client
}

func NeuesOpenMeteo(vorhersageURL, archivURL, ortURL string) *OpenMeteo {
	or := func(v, d string) string {
		if strings.TrimSpace(v) == "" {
			return d
		}
		return strings.TrimRight(v, "/")
	}
	return &OpenMeteo{
		VorhersageURL: or(vorhersageURL, "https://api.open-meteo.com/v1/forecast"),
		ArchivURL:     or(archivURL, "https://archive-api.open-meteo.com/v1/archive"),
		OrtURL:        or(ortURL, "https://geocoding-api.open-meteo.com/v1/search"),
		Client:        &http.Client{Timeout: 30 * time.Second},
	}
}

func (o *OpenMeteo) hole(ctx context.Context, basis string, q url.Values, ziel any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, basis+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("Wetterdienst nicht erreichbar: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Wetterdienst antwortet mit %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(ziel)
}

type omStunden struct {
	Hourly struct {
		Time       []string   `json:"time"`
		Strahlung  []*float64 `json:"shortwave_radiation"`
		Temperatur []*float64 `json:"temperature_2m"`
	} `json:"hourly"`
}

func (s omStunden) werte() []Wetter {
	var out []Wetter
	for i, t := range s.Hourly.Time {
		if i >= len(s.Hourly.Strahlung) || i >= len(s.Hourly.Temperatur) {
			break
		}
		if s.Hourly.Strahlung[i] == nil || s.Hourly.Temperatur[i] == nil {
			continue
		}
		zeit, err := time.Parse("2006-01-02T15:04", t)
		if err != nil {
			continue
		}
		out = append(out, Wetter{Zeit: zeit.UTC(), Strahlung: *s.Hourly.Strahlung[i], Temperatur: *s.Hourly.Temperatur[i]})
	}
	return out
}

func koord(lat, lon float64) url.Values {
	q := url.Values{}
	q.Set("latitude", strconv.FormatFloat(lat, 'f', 2, 64))
	q.Set("longitude", strconv.FormatFloat(lon, 'f', 2, 64))
	q.Set("hourly", "shortwave_radiation,temperature_2m")
	q.Set("timezone", "UTC")
	return q
}

func (o *OpenMeteo) Archiv(ctx context.Context, lat, lon float64, von, bis time.Time) ([]Wetter, error) {
	q := koord(lat, lon)
	q.Set("start_date", von.UTC().Format("2006-01-02"))
	q.Set("end_date", bis.UTC().Format("2006-01-02"))
	var s omStunden
	if err := o.hole(ctx, o.ArchivURL, q, &s); err != nil {
		return nil, err
	}
	return s.werte(), nil
}

func (o *OpenMeteo) Vorhersage(ctx context.Context, lat, lon float64, vergangeneTage, kommendeTage int) ([]Wetter, error) {
	q := koord(lat, lon)
	q.Set("past_days", strconv.Itoa(vergangeneTage))
	q.Set("forecast_days", strconv.Itoa(kommendeTage))
	var s omStunden
	if err := o.hole(ctx, o.VorhersageURL, q, &s); err != nil {
		return nil, err
	}
	return s.werte(), nil
}

func (o *OpenMeteo) Ort(ctx context.Context, name string) (float64, float64, error) {
	q := url.Values{}
	q.Set("name", name)
	q.Set("count", "1")
	q.Set("language", "de")
	q.Set("countryCode", "AT")
	var r struct {
		Results []struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := o.hole(ctx, o.OrtURL, q, &r); err != nil {
		return 0, 0, err
	}
	if len(r.Results) == 0 {
		return 0, 0, fmt.Errorf("Ort %q nicht gefunden", name)
	}
	return r.Results[0].Latitude, r.Results[0].Longitude, nil
}
