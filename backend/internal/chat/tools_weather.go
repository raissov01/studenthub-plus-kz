package chat

// Weather tool: Open-Meteo (free, no key). Geocode a city, then current weather + today's high/low. Public info, so
// it is offered in group and private chat. Output is one short line; the model phrases the final answer.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// toolHTTP is the HTTP client for the public-info tools (tests replace it).
var toolHTTP = &http.Client{Timeout: 8 * time.Second}

var (
	geocodeURL  = "https://geocoding-api.open-meteo.com/v1/search"
	forecastURL = "https://api.open-meteo.com/v1/forecast"
)

const defaultCity = "Astana"

func toolGet(ctx context.Context, raw string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := toolHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("tool http %d", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

// wmo maps a WMO weather code to a short description (kk, ru, en).
func wmo(code int, lang string) string {
	table := map[int][3]string{
		0: {"ашық", "ясно", "clear"}, 1: {"аздап бұлтты", "малооблачно", "mostly clear"}, 2: {"бұлтты", "облачно", "partly cloudy"},
		3: {"тұтас бұлтты", "пасмурно", "overcast"}, 45: {"тұман", "туман", "fog"}, 48: {"тұман", "изморозь", "rime fog"},
		51: {"сіркіреген жаңбыр", "морось", "light drizzle"}, 53: {"жаңбыр", "морось", "drizzle"}, 55: {"қою жаңбыр", "сильная морось", "dense drizzle"},
		61: {"жеңіл жаңбыр", "небольшой дождь", "light rain"}, 63: {"жаңбыр", "дождь", "rain"}, 65: {"қатты жаңбыр", "сильный дождь", "heavy rain"},
		66: {"мұзды жаңбыр", "ледяной дождь", "freezing rain"}, 67: {"мұзды жаңбыр", "ледяной дождь", "freezing rain"},
		71: {"жеңіл қар", "небольшой снег", "light snow"}, 73: {"қар", "снег", "snow"}, 75: {"қатты қар", "сильный снег", "heavy snow"},
		77: {"қар түйірлері", "снежная крупа", "snow grains"}, 80: {"нөсер", "ливень", "rain showers"}, 81: {"нөсер", "ливень", "rain showers"},
		82: {"қатты нөсер", "сильный ливень", "heavy showers"}, 85: {"қар нөсері", "снежный ливень", "snow showers"}, 86: {"қар нөсері", "снежный ливень", "snow showers"},
		95: {"найзағай", "гроза", "thunderstorm"}, 96: {"найзағай", "гроза с градом", "thunderstorm, hail"}, 99: {"найзағай", "гроза с градом", "thunderstorm, hail"},
	}
	if v, ok := table[code]; ok {
		return v[langIdx(lang)]
	}
	return [3]string{"белгісіз", "неизвестно", "unknown"}[langIdx(lang)]
}

func langIdx(lang string) int {
	switch lang {
	case "ru":
		return 1
	case "en":
		return 2
	}
	return 0
}

func geoLang(lang string) string {
	if lang == "ru" || lang == "en" {
		return lang
	}
	return "ru" // Open-Meteo geocoding has no kk; ru names resolve Kazakh cities
}

// weatherRun looks up {city} and returns a compact weather line.
func weatherRun(ctx context.Context, args json.RawMessage, lang string) (string, error) {
	var a struct {
		City string `json:"city"`
	}
	_ = json.Unmarshal(args, &a)
	city := strings.TrimSpace(a.City)
	if city == "" {
		city = defaultCity
	}
	if len([]rune(city)) > 60 {
		city = string([]rune(city)[:60])
	}
	var geo struct {
		Results []struct {
			Name      string  `json:"name"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	q := url.Values{"name": {city}, "count": {"1"}, "language": {geoLang(lang)}, "format": {"json"}}
	if err := toolGet(ctx, geocodeURL+"?"+q.Encode(), &geo); err != nil {
		return "", err
	}
	if len(geo.Results) == 0 {
		return [3]string{"Қала табылмады: " + sanitize(city, 60), "Город не найден: " + sanitize(city, 60), "City not found: " + sanitize(city, 60)}[langIdx(lang)], nil
	}
	g := geo.Results[0]
	var fc struct {
		Current struct {
			Temp     float64 `json:"temperature_2m"`
			Code     int     `json:"weather_code"`
			Wind     float64 `json:"wind_speed_10m"`
			Humidity float64 `json:"relative_humidity_2m"`
		} `json:"current"`
		Daily struct {
			Max []float64 `json:"temperature_2m_max"`
			Min []float64 `json:"temperature_2m_min"`
		} `json:"daily"`
	}
	fq := url.Values{
		"latitude": {fmt.Sprintf("%.4f", g.Latitude)}, "longitude": {fmt.Sprintf("%.4f", g.Longitude)},
		"current": {"temperature_2m,weather_code,wind_speed_10m,relative_humidity_2m"},
		"daily":   {"temperature_2m_max,temperature_2m_min"}, "timezone": {"auto"}, "forecast_days": {"1"},
	}
	if err := toolGet(ctx, forecastURL+"?"+fq.Encode(), &fc); err != nil {
		return "", err
	}
	hi, lo := math.NaN(), math.NaN()
	if len(fc.Daily.Max) > 0 {
		hi = fc.Daily.Max[0]
	}
	if len(fc.Daily.Min) > 0 {
		lo = fc.Daily.Min[0]
	}
	name := sanitize(g.Name, 60)
	cond := wmo(fc.Current.Code, lang)
	line := map[int]string{
		0: fmt.Sprintf("%s: қазір %+.0f°C, %s, жел %.0f км/сағ, ылғалдылық %.0f%%. Бүгін: %+.0f°…%+.0f°C.", name, fc.Current.Temp, cond, fc.Current.Wind, fc.Current.Humidity, lo, hi),
		1: fmt.Sprintf("%s: сейчас %+.0f°C, %s, ветер %.0f км/ч, влажность %.0f%%. Сегодня: %+.0f°…%+.0f°C.", name, fc.Current.Temp, cond, fc.Current.Wind, fc.Current.Humidity, lo, hi),
		2: fmt.Sprintf("%s: now %+.0f°C, %s, wind %.0f km/h, humidity %.0f%%. Today: %+.0f°…%+.0f°C.", name, fc.Current.Temp, cond, fc.Current.Wind, fc.Current.Humidity, lo, hi),
	}[langIdx(lang)]
	return line, nil
}
