"""Send N sequential POST /v1/orders/validate requests and print latency percentiles.

Usage: python3 scripts/loadtest.py [base_url] [n]
"""
import json, statistics, sys, time, urllib.request

base = sys.argv[1] if len(sys.argv) > 1 else "http://localhost:8080"
n = int(sys.argv[2]) if len(sys.argv) > 2 else 1000
body = json.dumps({"id": "PO-LOAD", "supplier": "acme-industrial", "lines": [
    {"sku": "BOLT-M8", "quantity": 500, "unit_price": "0.45"},
    {"sku": "NUT-M8", "quantity": 500, "unit_price": "0.12"},
    {"sku": "GLOVE-NITRL", "quantity": 20, "unit_price": "9.49"}]}).encode()
lat = []
for _ in range(n):
    req = urllib.request.Request(base + "/v1/orders/validate", data=body, method="POST")
    t = time.perf_counter()
    with urllib.request.urlopen(req) as r:
        r.read()
        assert r.status == 200
    lat.append((time.perf_counter() - t) * 1000)
lat.sort()
print(f"requests={n} p50={statistics.median(lat):.2f}ms p95={lat[int(n*0.95)-1]:.2f}ms p99={lat[int(n*0.99)-1]:.2f}ms")
