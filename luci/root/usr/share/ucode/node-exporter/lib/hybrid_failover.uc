// Read the latest compact snapshot via rpcd from inside the exporter jail.
const sample = ubus.call("hybrid-failover", "channel_metrics");
if (!sample)
	return false;

gauge("hybrid_failover_engine_running", "Engine running marker present.")(null, sample.running ? 1 : 0);
gauge("hybrid_failover_sample_fresh", "Channel sample available from the last 15 seconds.")(null, sample.fresh ? 1 : 0);
if (!sample.fresh)
	return true;

gauge("hybrid_failover_sample_timestamp_seconds", "Unix time of the latest sample.")(null, sample.updated);
const prefix = "hybrid_failover_channel_";
const info = gauge(prefix + "info", "Channel name and subscription by stable ID.");
const fields = [
	[ gauge(prefix + "excluded", "Excluded from channel selection by the user."), "excluded" ],
	[ gauge(prefix + "up", "Availability after the configured failure threshold."), "up" ],
	[ gauge(prefix + "probe_success", "Raw result of the last completed probe."), "success" ],
	[ gauge(prefix + "probe_duration_seconds", "Latency of the latest successful probe in seconds."), "duration" ],
	[ gauge(prefix + "probe_timestamp_seconds", "Unix time of the last completed probe."), "checked" ],
	[ gauge(prefix + "probes_paused", "Probe loop paused due to low traffic."), "paused" ],
	[ counter(prefix + "receive_bytes_total", "Total bytes received."), "rx" ],
	[ counter(prefix + "transmit_bytes_total", "Total bytes transmitted."), "tx" ],
	[ counter(prefix + "connections_total", "Total connections opened."), "conns" ],
	[ gauge(prefix + "active_connections", "Currently open connections."), "active" ],
	[ gauge(prefix + "receive_bytes_per_second", "Received bytes per second."), "rx_rate" ],
	[ gauge(prefix + "transmit_bytes_per_second", "Transmitted bytes per second."), "tx_rate" ],
	[ gauge(prefix + "new_connections_per_second", "Connections opened per second."), "new_rate" ]
];

for (let key, row in sample.channels) {
	let parts = split(key, "/");
	if (length(parts) != 2)
		return false;
	row.labels = { section: parts[0], channel: parts[1] };
	info({section:parts[0], channel:parts[1], name:row.name || parts[1], subscription:row.subscription || ""}, 1);
	row.excluded = row.excluded ? 1 : 0;
	row.paused = row.paused ? 1 : 0;
	row.new_rate /= 100.0;
	// Unknown, failed and below-threshold checks are different states.
	if (row.delay == 0)
		row.up = null;
	if (row.checked)
		row.success = row.delay > 0 && !row.held ? 1 : 0;
	if (row.success)
		row.duration = row.delay / 1000.0;
}

// Keep each metric family contiguous in the Prometheus text format.
for (let field in fields)
	for (let key, row in sample.channels)
		if (row[field[1]] != null)
			field[0](row.labels, row[field[1]]);
