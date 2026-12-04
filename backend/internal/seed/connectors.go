// NodeConnectors adapts the integration framework to nodes.ConnectorService.
package seed

import (
	"context"

	"soar/backend/internal/integrations"
	"soar/backend/internal/nodes"
)

type NodeConnectors struct{ FW *integrations.Framework }

func (c NodeConnectors) LookupIntel(ctx context.Context, provider, action string, params map[string]any) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, provider, action, params)
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) SearchSIEM(ctx context.Context, query, timeRange string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "wazuh-siem", "search", map[string]any{"query": query, "timerange": timeRange})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) EDRAsset(ctx context.Context, asset string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "crowdstrike-edr", "asset", map[string]any{"asset": asset})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) EDRIsolate(ctx context.Context, host, reason string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "aegis-edr", "isolate_host", map[string]any{"host": host, "reason": reason})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) EDRLiftIsolation(ctx context.Context, host string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "aegis-edr", "lift_isolation", map[string]any{"host": host})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) PostSlack(ctx context.Context, channel, message string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "slack", "post", map[string]any{"channel": channel, "message": message})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) SendEmail(ctx context.Context, from, to, subject, body string) (map[string]any, error) {
	params := map[string]any{"to": to, "subject": subject, "body": body}
	if from != "" {
		params["from"] = from
	}
	res, err := c.FW.Execute(ctx, "smtp-email", "send", params)
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (c NodeConnectors) PostDiscord(ctx context.Context, title, message string) (map[string]any, error) {
	res, err := c.FW.Execute(ctx, "discord", "post", map[string]any{"title": title, "message": message})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

var _ nodes.ConnectorService = NodeConnectors{}
