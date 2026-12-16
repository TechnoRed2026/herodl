package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"herodl/internal/proxy"
	"herodl/internal/store"
)

func validateProxy(c proxy.Config, choice string) error {
	if u, err := url.Parse(choice); err == nil && u.User != nil {
		if pass, ok := u.User.Password(); ok && !strings.HasPrefix(pass, "$") {
			return errors.New("use a ${PROXY_PASS} environment reference, not a stored password")
		}
	}
	client, err := c.Client(choice)
	if err == nil {
		client.CloseIdleConnections()
	}
	return err
}
func proxyLabel(s string) string {
	if strings.Contains(s, "://") {
		return "custom URL"
	}
	return clean(s)
}
func (a *app) proxyCommand(ctx context.Context, args []string) error {
	c := &a.cfg.Proxy
	if len(args) == 0 || args[0] == "list" {
		fmt.Println("default:", proxyLabel(c.Default))
		for _, k := range slices.Sorted(maps.Keys(c.Named)) {
			fmt.Println(clean(k))
		}
		fmt.Println("bypass:", clean(strings.Join(c.NoProxy, ",")))
		return nil
	}
	switch {
	case args[0] == "test" && len(args) <= 2:
		s, err := c.Test(ctx, at(args, 1))
		if err == nil {
			fmt.Println(s)
		}
		return err
	case args[0] == "add" && len(args) == 3:
		name, raw := args[1], args[2]
		if name == "" || strings.ContainsAny(name, " :/") || strings.EqualFold(name, "none") || strings.EqualFold(name, "system") || !strings.Contains(raw, "://") {
			return errors.New("expected a unique name and a proxy URL")
		}
		if err := validateProxy(*c, raw); err != nil {
			return err
		}
		if c.Named == nil {
			c.Named = map[string]string{}
		}
		c.Named[name] = raw
	case args[0] == "use" && len(args) == 2:
		if err := validateProxy(*c, args[1]); err != nil {
			return err
		}
		c.Default = args[1]
	case args[0] == "bypass" && len(args) == 2:
		c.NoProxy = strings.Split(args[1], ",")
	default:
		return errors.New("expected proxy list, test [NAME], add NAME URL, use NAME, or bypass HOSTS")
	}
	return store.Write(filepath.Join(a.base, "settings.json"), a.cfg)
}
