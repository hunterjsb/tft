// Package riot is a client for the Riot API methods a TFT product key can reach.
package riot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 10 * time.Second}

// APIError is a non-200 answer from Riot.
type APIError struct {
	Status int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Riot API answered %d", e.Status)
}

// IsStatus reports whether err is a Riot answer with the given HTTP status.
func IsStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

// platformHost is one game server ("na1", "euw1"). It serves summoner and
// spectator lookups.
func platformHost(platform string) string {
	return "https://" + strings.ToLower(platform) + ".api.riotgames.com"
}

// regionalHost is the continent host holding a platform's match history.
// Asking the wrong continent is not an error: it answers 200 with no games.
func regionalHost(platform string) string {
	region := "americas"
	switch strings.ToLower(platform) {
	case "euw1", "eun1", "tr1", "ru", "me1":
		region = "europe"
	case "kr", "jp1":
		region = "asia"
	case "oc1", "sg2", "tw2", "vn2", "ph2", "th2":
		region = "sea"
	}
	return "https://" + region + ".api.riotgames.com"
}

func get(url string, result any) error {
	body, err := getRaw(url)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, result)
}

// getRaw returns a 200 answer's body, pacing itself under the rate limit.
func getRaw(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// The key rides in a header so a failed request's error text never carries it.
	req.Header.Set("X-Riot-Token", os.Getenv("RIOT_API_KEY"))

	for attempt := 1; ; attempt++ {
		limiterFor(req.URL.Host).wait()

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}

		switch {
		case resp.StatusCode == http.StatusOK:
			return body, nil
		case resp.StatusCode == http.StatusTooManyRequests && attempt < 4:
			// Every process using the key shares Riot's count, so the local
			// one can run behind it.
			sleep(retryAfter(resp))
		default:
			return nil, &APIError{Status: resp.StatusCode}
		}
	}
}

func retryAfter(resp *http.Response) time.Duration {
	seconds, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || seconds < 1 {
		seconds = 1
	}
	return time.Duration(seconds) * time.Second
}
