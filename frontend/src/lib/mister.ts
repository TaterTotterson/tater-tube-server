// MiSTer's CIFS script uses commas for mount options. Keep generated INI
// values literal even on older versions that source the file in a shell.
export const validMiSTerPassword = (value: string) => /^[A-Za-z0-9_.@%+=!-]{8,128}$/.test(value);

export function validMiSTerIP(server: string) {
	const parts = server.split(".");
	return (
		parts.length === 4 &&
		parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) < 256) &&
		Number(parts[0]) > 0 &&
		parts[0] !== "127" &&
		Number(parts[0]) < 224
	);
}

export function misterConfig(
	server: string,
	share: string,
	user: string,
	password: string,
	boot: boolean,
) {
	const name = /^[a-zA-Z][a-zA-Z0-9_-]{0,30}$/;
	if (
		!validMiSTerIP(server) ||
		!name.test(share) ||
		!name.test(user) ||
		!validMiSTerPassword(password)
	) {
		throw new Error("Check your Tater IP address and MiSTer login.");
	}
	return [
		`SERVER="${server}"`,
		`SHARE="${share}"`,
		`USERNAME="${user}"`,
		`PASSWORD="${password}"`,
		'LOCAL_DIR="cifs"',
		'ADDITIONAL_MOUNT_OPTIONS="ro"',
		`MOUNT_AT_BOOT="${boot}"`,
		"",
	].join("\n");
}
