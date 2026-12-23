import assert from "node:assert/strict";
import { test } from "node:test";
import { packingMode, scanIntervals } from "../src/lib/taterpak.ts";

test("Game Library and TaterPak share the same schedule for old and customized settings", () => {
	assert.deepEqual(scanIntervals({ root: "/roms" }), { hours: 6, minutes: 5 });
	assert.deepEqual(scanIntervals({ fullScanHours: 12, changeCheckMinutes: 15 }), {
		hours: 12,
		minutes: 15,
	});
});

test("The systems view shows the configured compression mode and default", () => {
	assert.equal(packingMode({}), "Standard · 32 inputs");
	assert.equal(packingMode({ mode: "64" }), "Maximum · 64 inputs");
	assert.equal(packingMode({ mode: "fast" }), "Fast load");
});
