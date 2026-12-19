import assert from "node:assert/strict";
import { test } from "node:test";
import {
	dashboardPoster,
	dashboardPreview,
	playingTitle,
	streamsByPlayer,
} from "../src/components/playback/nowPlaying.ts";

test("players keep their places as activity order changes, including duplicate names", () => {
	const a = { user_name: "Bedroom", player_id: "one", file_path: "A.mkv", id: "a" };
	const b = { user_name: "Living room", player_id: "two", file_path: "B.mkv", id: "b" };
	const c = { ...b, player_id: "three", id: "c" };
	const first = Object.freeze([b, a, c]);
	const second = [c, b, a];
	assert.deepEqual(streamsByPlayer(first), [a, c, b]);
	assert.deepEqual(streamsByPlayer(second), [a, c, b]);
	assert.deepEqual(streamsByPlayer([b]), [b]);
	assert.deepEqual(streamsByPlayer([]), []);
});

test("preview URLs change per frame but retain the media key and never accept player URLs", () => {
	const key = "0123456789abcdef01234567";
	const base = `/api/files/active-streams/preview/${key}/`;
	for (const index of [0, 1, 9999]) {
		const src = base + index;
		assert.deepEqual(dashboardPreview({ seek_preview: src }), { src, key });
	}
	for (const src of [
		undefined,
		"",
		base,
		`${base}-1`,
		`${base}10000`,
		`${base}1?player_token=secret`,
		`https://example.org${base}0`,
		"/api/v1/player/seek-preview?path=movie.mkv",
	]) {
		assert.equal(dashboardPreview({ seek_preview: src }), undefined);
	}
});

test("playback titles and poster fallback", () => {
	const stream = {
		file_path: "Shows/Season 1/ep01.mkv",
		media_title: "Pilot",
		series_title: "Orbit",
	};
	assert.equal(playingTitle(stream), "Orbit · Pilot");
	assert.equal(playingTitle({ ...stream, media_title: "Orbit S01E01" }), "Orbit S01E01");
	assert.equal(playingTitle({ file_path: stream.file_path }), "ep01.mkv");
	const poster = "/api/files/active-streams/artwork/0123456789abcdef01234567";
	assert.equal(dashboardPoster({ poster }), poster);
	for (const value of [
		undefined,
		"https://another.example/cover",
		poster + "?player_token=secret",
		"/api/v1/player/artwork/local",
	]) {
		assert.equal(dashboardPoster({ poster: value }), undefined);
	}
});
