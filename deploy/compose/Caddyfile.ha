{$DOMAIN} {
	reverse_proxy app1:8080 app2:8080 {
		lb_policy round_robin
		# Active checks take a failing instance out within about 2 s.
		health_uri /healthz
		health_interval 2s
		health_timeout 1s
		# Until then, a request that can't reach an instance is retried on the other.
		lb_try_duration 5s
		fail_duration 10s
		# SSE streams must flush immediately.
		flush_interval -1
	}
}
