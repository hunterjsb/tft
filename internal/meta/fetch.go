package meta

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// MetaTFT's own site loads its comps page from these. Neither is a
// documented API, so either may change shape without notice.
const (
	clusterInfoURL = "https://api-hc.metatft.com/tft-comps-api/latest_cluster_info"
	compsDataURL   = "https://api-hc.metatft.com/tft-comps-api/comps_data?queue=1100"
)

const (
	clusterInfoFile = "cluster_info.json"
	compsDataFile   = "comps_data.json"
)

var client = &http.Client{Timeout: 30 * time.Second}

// Read loads the model stored in dir and reports when it was fetched.
func Read(dir string) (*Model, time.Time, error) {
	stat, err := os.Stat(filepath.Join(dir, clusterInfoFile))
	if err != nil {
		return nil, time.Time{}, err
	}
	clusterInfo, err := os.ReadFile(filepath.Join(dir, clusterInfoFile))
	if err != nil {
		return nil, time.Time{}, err
	}
	compsData, err := os.ReadFile(filepath.Join(dir, compsDataFile))
	if err != nil {
		return nil, time.Time{}, err
	}
	model, err := Parse(clusterInfo, compsData)
	return model, stat.ModTime(), err
}

// Fetch downloads the current model from MetaTFT and stores it in dir. The
// stored model is left alone unless the new one parses.
func Fetch(dir string) (*Model, error) {
	clusterInfo, err := download(clusterInfoURL)
	if err != nil {
		return nil, err
	}
	compsData, err := download(compsDataURL)
	if err != nil {
		return nil, err
	}
	model, err := Parse(clusterInfo, compsData)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// The cluster file goes last: its timestamp is the age of the pair.
	if err := replace(filepath.Join(dir, compsDataFile), compsData); err != nil {
		return nil, err
	}
	if err := replace(filepath.Join(dir, clusterInfoFile), clusterInfo); err != nil {
		return nil, err
	}
	return model, nil
}

func download(url string) ([]byte, error) {
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "personal-tft-stats")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	_ = response.Body.Close()
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MetaTFT answered %d for %s", response.StatusCode, url)
	}
	return body, nil
}

func replace(path string, content []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
