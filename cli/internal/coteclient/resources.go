package coteclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// GPUInfo describes a local or remote GPU attached to a node.
type GPUInfo struct {
	Name    string `json:"name"`
	VRAMGB  int    `json:"vram_gb,omitempty"`
	UtilPct *int   `json:"util_pct,omitempty"`
}

// HardwareInfo describes non-secret compute hardware on a node.
type HardwareInfo struct {
	OS     string    `json:"os,omitempty"`
	Arch   string    `json:"arch,omitempty"`
	CPUs   int       `json:"cpus,omitempty"`
	RAMGB  int       `json:"ram_gb,omitempty"`
	GPUs   []GPUInfo `json:"gpus,omitempty"`
	Source string    `json:"source,omitempty"`
}

// LocalModelInfo describes a model listed by a local runtime. Hosted marks one
// that Ollama lists but runs in its cloud, not on this machine.
type LocalModelInfo struct {
	Runtime string `json:"runtime"`
	Name    string `json:"name"`
	Loaded  bool   `json:"loaded,omitempty"`
	Hosted  bool   `json:"hosted,omitempty"`
	SizeGB  string `json:"size_gb,omitempty"`
}

// CloudToolInfo describes whether a cloud/dev CLI is available on PATH.
type CloudToolInfo struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Category  string `json:"category,omitempty"`
}

// APIAccessInfo records boolean API presence only — never key values.
type APIAccessInfo struct {
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
	EnvVar     string `json:"env_var,omitempty"`
}

// SessionResourceItem describes a session-memory or manually reported resource
// (e.g. Google Colab credits, Kaggle GPU quota, RunPod pod, OpenRouter balance).
type SessionResourceItem struct {
	Category           string `json:"category"`
	Name               string `json:"name"`
	Status             string `json:"status,omitempty"`
	InUse              bool   `json:"in_use,omitempty"`
	Credits            string `json:"credits,omitempty"`
	Note               string `json:"note,omitempty"`
	RefreshIntervalMin int    `json:"refresh_interval_min,omitempty"`
	Source             string `json:"source,omitempty"`
	UpdatedAt          string `json:"updated_at,omitempty"`
	AccountFingerprint string `json:"account_fingerprint,omitempty"`
}

// QuotaEntry describes a harness or cloud subscription quota and next reset time.
type QuotaEntry struct {
	Harness            string `json:"harness"`
	Plan               string `json:"plan,omitempty"`
	UsedPct            *int   `json:"used_pct,omitempty"`
	RemainingPct       *int   `json:"remaining_pct,omitempty"`
	Credits            string `json:"credits,omitempty"`
	ResetAt            string `json:"reset_at,omitempty"`
	RefreshIntervalMin int    `json:"refresh_interval_min,omitempty"`
	Note               string `json:"note,omitempty"`
	Source             string `json:"source,omitempty"`
	UpdatedAt          string `json:"updated_at,omitempty"`
	AccountFingerprint string `json:"account_fingerprint,omitempty"`
}

// MachinePolicy is what this machine reports about its own collaboration limits.
type MachinePolicy struct {
	CollabCeiling      string   `json:"collab_ceiling"`
	RemoteCollabChange string   `json:"remote_collab_change"`
	AutoAllowed        []string `json:"auto_allowed"`
	RequireSigned      bool     `json:"require_signed"`
}

// ResourceReportPayload is sent to POST /api/cote/resources/report (non-destructive merge).
type ResourceReportPayload struct {
	ShareWithPeers *bool                 `json:"share_with_peers,omitempty"`
	Hardware       *HardwareInfo         `json:"hardware,omitempty"`
	LocalModels    []LocalModelInfo      `json:"local_models,omitempty"`
	CloudTools     []CloudToolInfo       `json:"cloud_tools,omitempty"`
	APIAccess      []APIAccessInfo       `json:"api_access,omitempty"`
	SessionItems   []SessionResourceItem `json:"session_items,omitempty"`
	Quotas         []QuotaEntry          `json:"quotas,omitempty"`
	MachinePolicy  *MachinePolicy        `json:"machine_policy,omitempty"`
}

// ReportResources pushes a non-secret resource or quota report to the hub.
func (c *Client) ReportResources(token string, payload ResourceReportPayload) error {
	status, raw, err := c.postJSON("/api/cote/resources/report", token, payload)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("report resources failed (%d): %s", status, string(raw))
	}
	var res struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	return nil
}

// ProbeOllamaModels queries a local Ollama daemon's /api/tags and /api/ps endpoints (800ms timeout).
func ProbeOllamaModels(baseURL string) []LocalModelInfo {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	loadedSet := map[string]bool{}
	if resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/ps"); err == nil {
		defer resp.Body.Close()
		var ps struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.NewDecoder(resp.Body).Decode(&ps) == nil {
			for _, m := range ps.Models {
				if m.Name != "" {
					loadedSet[m.Name] = true
				}
			}
		}
	}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/api/tags")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	var tags struct {
		Models []struct {
			Name       string `json:"name"`
			Size       int64  `json:"size"`
			RemoteHost string `json:"remote_host"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return nil
	}
	out := make([]LocalModelInfo, 0, len(tags.Models))
	for _, m := range tags.Models {
		if m.Name == "" {
			continue
		}
		sizeStr := ""
		if m.Size > 0 && m.RemoteHost == "" { // a hosted model's size is only its manifest
			sizeStr = fmt.Sprintf("%.1f GB", float64(m.Size)/(1<<30))
		}
		out = append(out, LocalModelInfo{
			Runtime: "ollama",
			Name:    m.Name,
			Loaded:  loadedSet[m.Name],
			Hosted:  m.RemoteHost != "",
			SizeGB:  sizeStr,
		})
	}
	return out
}

// ProbeLMStudioModels queries a local LM Studio server's /v1/models endpoint (800ms timeout).
func ProbeLMStudioModels(baseURL string) []LocalModelInfo {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/v1/models")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	var res struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil
	}
	out := make([]LocalModelInfo, 0, len(res.Data))
	for _, m := range res.Data {
		if m.ID != "" {
			out = append(out, LocalModelInfo{
				Runtime: "lmstudio",
				Name:    m.ID,
				Loaded:  true,
			})
		}
	}
	return out
}
