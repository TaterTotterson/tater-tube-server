import assert from "node:assert/strict";
import { test } from "node:test";
import { misterConfig, validMiSTerIP, validMiSTerPassword } from "../src/lib/mister.ts";

test("MiSTer uses a read-only cifs mount with optional boot connection", () => {
	const config = (boot) =>
		misterConfig("192.168.1.2", "TaterMiSTer", "mister", "example-123", boot);
	assert.equal(
		config(false),
		[
			'SERVER="192.168.1.2"',
			'SHARE="TaterMiSTer"',
			'USERNAME="mister"',
			'PASSWORD="example-123"',
			'LOCAL_DIR="cifs"',
			'ADDITIONAL_MOUNT_OPTIONS="ro"',
			'MOUNT_AT_BOOT="false"',
			"",
		].join("\n"),
	);
	assert.match(config(true), /MOUNT_AT_BOOT="true"/);
});

test("reject web ports, unsafe INI entries and extra CIFS options", () => {
	for (const address of ["", "127.0.0.1", "192.168.0.3:8080", "1.1.256.1", "x\nSERVER=other"]) {
		assert.equal(validMiSTerIP(address), false);
	}
	for (const password of [
		"short",
		"pass,other",
		"sample$variable",
		"word\nbreak",
		'quoted"value',
		"a".repeat(129),
	]) {
		assert.equal(validMiSTerPassword(password), false);
	}
	assert.throws(() => misterConfig("10.0.0.1", "bad\nshare", "mister", "example-123", false));
});
