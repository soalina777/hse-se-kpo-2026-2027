#!/usr/bin/env python3
"""Exercise all gateway routes, asynchronous payment and duplicate delivery."""
import base64
import concurrent.futures
import json
import os
import time
import urllib.error
import urllib.request
import uuid

API = os.environ.get("MARKET_URL", "http://127.0.0.1:8080")
BROKER = os.environ.get("RABBITMQ_MANAGEMENT_URL", "http://127.0.0.1:15672")
AUTH = base64.b64encode(
    os.environ.get("RABBITMQ_MANAGEMENT_AUTH", "market:market_dev").encode()
).decode()
USER = "smoke-" + uuid.uuid4().hex


def request(base, path, status, *, method="GET", body=None, headers=None):
    headers = dict(headers or {})
    payload = None
    if body is not None:
        payload = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=payload, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as response:
            actual, result = response.status, response.read()
    except urllib.error.HTTPError as error:
        actual, result = error.code, error.read()
    assert actual == status, (method, path, status, actual, result)
    return json.loads(result)


def api(path, status=200, *, method="GET", body=None, user=USER):
    return request(API, path, status, method=method, body=body, headers={"X-User-ID": user})


def top_up(amount):
    return api("/accounts/top-up", method="POST", body={"amount": amount})


def order(amount, user=USER):
    data = api("/orders", 201, method="POST", body={"amount": amount, "description": "Smoke"}, user=user)
    assert data["status"] == "NEW", data
    return data["id"]


def wait_status(order_id, expected, user=USER):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        data = api("/orders/" + order_id, user=user)
        if data["status"] != "NEW":
            assert data["status"] == expected, data
            return
        time.sleep(0.2)
    raise AssertionError(f"{order_id}: timed out waiting for {expected}")


def duplicate(order_id, amount):
    for message_id in (order_id, uuid.uuid4().hex):
        data = request(
            BROKER, "/api/exchanges/%2F/amq.default/publish", 200, method="POST",
            headers={"Authorization": "Basic " + AUTH},
            body={
                "properties": {"delivery_mode": 2, "message_id": message_id},
                "routing_key": "vyshmarket.payment.requested",
                "payload": json.dumps({"order_id": order_id, "user_id": USER, "amount": amount}),
                "payload_encoding": "string",
            },
        )
        assert data["routed"], data


def main():
    api("/accounts/balance", 404)
    api("/accounts/top-up", 404, method="POST", body={"amount": 1})
    limit_user = USER + "-balance-limit"
    api("/accounts", 201, method="POST", user=limit_user)
    limit = (1 << 63) - 1
    assert api("/accounts/top-up", method="POST", body={"amount": limit}, user=limit_user)["balance"] == limit
    api("/accounts/top-up", 409, method="POST", body={"amount": 1}, user=limit_user)
    assert api("/accounts/balance", user=limit_user)["balance"] == limit
    assert api("/accounts", 201, method="POST")["balance"] == 0
    api("/accounts", 409, method="POST")
    api("/accounts/top-up", 400, method="POST", body={"amount": -50})
    assert top_up(10000)["balance"] == 10000

    first = order(3000)
    wait_status(first, "FINISHED")
    assert api("/accounts/balance")["balance"] == 7000
    duplicate(first, 3000)
    # This request goes through the same broker queue after both duplicate deliveries.
    wait_status(order(1000), "FINISHED")
    assert api("/accounts/balance")["balance"] == 6000

    failed = order(999999)
    wait_status(failed, "CANCELLED")
    missing_user = USER + "-no-account"
    wait_status(order(1, missing_user), "CANCELLED", missing_user)
    api("/orders/" + first, 404, user=missing_user)
    assert {item["id"] for item in api("/orders")} >= {first, failed}
    assert api("/accounts/balance")["balance"] == 6000
    print("OK: six API routes, successful and failed payments, user isolation, duplicate deliveries")

    with concurrent.futures.ThreadPoolExecutor(max_workers=12) as pool:
        credits = []
        orders = []
        for _ in range(20):
            credits.append(pool.submit(top_up, 100))
            orders.append(pool.submit(order, 200))
        for credit in credits:
            credit.result()
        for job in orders:
            wait_status(job.result(), "FINISHED")
    assert api("/accounts/balance")["balance"] == 4000

    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        competing = list(pool.map(order, [3000, 3000]))
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        statuses = [api("/orders/" + item)["status"] for item in competing]
        if "NEW" not in statuses:
            break
        time.sleep(0.2)
    assert sorted(statuses) == ["CANCELLED", "FINISHED"], statuses
    assert api("/accounts/balance")["balance"] == 1000
    print("OK: concurrent credits and debits, competing orders cannot overdraw")


if __name__ == "__main__":
    main()
