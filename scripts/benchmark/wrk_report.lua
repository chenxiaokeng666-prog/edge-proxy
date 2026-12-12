-- Prints the totals of a wrk run as one line of JSON for run.py.
function done(summary, latency, requests)
  local e = summary.errors
  io.write(string.format(
    'RESULT {"duration_s": %.3f, "requests": %d, ' ..
    '"errors": {"connect": %d, "read": %d, "write": %d, "status": %d, "timeout": %d}, ' ..
    '"p50_ms": %.3f, "p99_ms": %.3f}\n',
    summary.duration / 1e6, summary.requests,
    e.connect, e.read, e.write, e.status, e.timeout,
    latency:percentile(50) / 1e3, latency:percentile(99) / 1e3))
end
