import assert from "node:assert/strict";
import { test } from "node:test";
import { validConnectXIP } from "../src/lib/connectx.ts";

test("Aurora ConnectX needs a single private Xbox 360 address", () => {
	for (const ip of ["10.0.1.2", "192.168.2.50", "172.16.20.1", "172.31.30.9"]) {
		assert.ok(validConnectXIP(ip), ip);
	}
	for (const ip of [
		"",
		"0.0.0.0",
		"10.1.01.2",
		"10.1.2.256",
		"10.1.2.*",
		"172.32.1.1",
		"192.168.0.1/24",
		"127.0.0.1",
		"example.com",
	]) {
		assert.equal(validConnectXIP(ip), false, ip);
	}
});
