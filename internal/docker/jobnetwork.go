package docker

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
)

// JobNetwork is the network of one job: a bridge named Bridge. An internal one
// has no way out through Docker.
type JobNetwork struct {
	Subnet   netip.Prefix
	Name     string
	Bridge   string
	Internal bool
}

// CreateJobNetwork creates the network of a new job.
func (c *Client) CreateJobNetwork(ctx context.Context, n *JobNetwork) error {
	body := struct {
		networkWire
		Internal bool
	}{Internal: n.Internal}
	body.Name, body.Driver = n.Name, "bridge"
	body.Options = map[string]string{optICC: "false", optBridgeName: n.Bridge}
	body.Labels = c.managedLabels(nil)
	body.IPAM.Config = []ipamConfig{{Subnet: n.Subnet.String()}}
	return c.call(ctx, "network", http.MethodPost, "/networks/create", nil, body, nil, 0)
}

// RemoveNetwork removes a network. One that is gone is no error; one a
// container still uses is refused by the daemon.
func (c *Client) RemoveNetwork(ctx context.Context, name string) error {
	err := c.call(ctx, "network", http.MethodDelete, "/networks/"+url.PathEscape(name), nil, nil, nil, 0)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// ListJobNetworks lists the names of the networks this client created.
func (c *Client) ListJobNetworks(ctx context.Context) ([]string, error) {
	var got []struct{ Name string }
	if err := c.call(ctx, "networks", http.MethodGet, "/networks", managedFilter(nil), nil, &got, listLimit); err != nil {
		return nil, err
	}
	names := make([]string, len(got))
	for i := range got {
		names[i] = got[i].Name
	}
	return names, nil
}
