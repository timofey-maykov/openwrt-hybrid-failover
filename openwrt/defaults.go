// Package openwrt shares the exact installed template with first-run setup.
package openwrt

import _ "embed"

//go:embed etc/config/hybrid-failover
var DefaultConfig string
