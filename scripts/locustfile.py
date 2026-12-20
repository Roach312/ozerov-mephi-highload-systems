"""Additional load profile. Fifty users issue up to ten requests/s each."""
import math
from datetime import datetime, timezone

from locust import FastHttpUser, constant_throughput, task


class Emitter(FastHttpUser):
    wait_time = constant_throughput(10)
    event = 0

    @task
    def emit(self):
        self.event += 1
        self.client.post("/analyze?stream=1", json={
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "cpu": 56,
            "rps": 500 + 12 * math.sin(self.event / 8) + (160 if self.event % 101 == 0 else 0),
        })
