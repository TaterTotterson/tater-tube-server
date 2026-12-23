// Match the controller's single private IPv4 selector. A CIDR range would
// permit the entire subnet to negotiate the legacy SMB dialect.
export function validConnectXIP(value: string) {
	const parts = value.split(".");
	if (parts.length !== 4 || !parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) < 256)) {
		return false;
	}
	const [first, second] = parts.map(Number);
	return (
		first === 10 ||
		(first === 172 && second >= 16 && second <= 31) ||
		(first === 192 && second === 168)
	);
}
