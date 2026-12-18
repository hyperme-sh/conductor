package machineingress

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hyperme-sh/hypermesh-conductor/internal/capabilitydispatch"
)

// Placement can confirm the existing lease but cannot redirect a credential.
type placement struct {
	Operation string `json:"operation_id"`
	Project   string `json:"project_id"`
	Target    string `json:"target"`
	Device    string `json:"device_id"`
	Lease     string `json:"model_lease_id"`
	Route     string `json:"model_route"`
}

func (m ModelLease) placed(ctx context.Context, f Fact, httpClient *http.Client) bool {
	deadline := time.Unix(0, int64(f.Expires*1e9))
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	want := placement{f.Operation, f.Project, "hypermesh_host", f.Device, f.ModelLease, f.Route}
	body, _ := json.Marshal(want)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(m.Orchestrator, "/")+"/v1/placements", bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if httpClient != nil {
		client.Transport = httpClient.Transport
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	var got placement
	return err == nil && resp.StatusCode == http.StatusOK && len(raw) <= 4096 && capabilitydispatch.Decode(raw, &got) == nil && got == want && time.Now().Before(deadline)
}
