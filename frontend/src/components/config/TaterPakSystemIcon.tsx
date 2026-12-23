import { Gamepad2 } from "lucide-react";
import misterKun from "../../assets/mister-kun.svg";

function arcadeCabinet(body: string, trim: string, screen: string) {
	return (
		<g>
			<path d="M14 3h24v7l-2 2 2 10 4 5-3 13H13l-3-13 4-5 2-10-2-2z" fill={body} stroke={trim} />
			<path d="M16 5h20v5H16zM12 26h28v4H12z" fill={trim} />
			<rect x="17" y="13" width="18" height="11" rx="2" fill="#242936" />
			<path d="m20 19 3 2 3-5 3 4 3-2" fill="none" stroke={screen} />
			<path d="M19 28v-4" stroke="#d0d3dc" />
			<circle cx="19" cy="24" r="2" fill={screen} />
			<circle cx="29" cy="28" r="1.6" fill="#e27464" />
			<circle cx="34" cy="28" r="1.6" fill="#ecd28c" />
			<path d="M23 34h6v3h-6z" fill="#282c38" />
		</g>
	);
}

function desktopGame(body: string, bezel: string, symbol: React.ReactNode) {
	return (
		<g>
			<rect x="8" y="5" width="33" height="23" rx="4" fill={body} />
			<rect x="11" y="8" width="27" height="16" rx="3" fill={bezel} />
			{symbol}
			<path d="M21 28h7v4h-7zM4 34h44v5H4z" fill={body} />
			<path d="M10 35h33v2H10z" fill={bezel} />
		</g>
	);
}

// Small hardware illustrations used in the systems list and game header.
const consoles: Record<string, React.ReactNode> = {
	mister: <image href={misterKun} x="6" y="1" width="40" height="40" />,
	nes: (
		<g>
			<rect x="3" y="6" width="46" height="32" rx="3" fill="#969396" />
			<rect x="3" y="5" width="46" height="21" rx="2" fill="#dad8cf" />
			<path fill="#222328" d="M35 5h8v33h-8z" />
			<path fill="#aeaca7" d="M6 9h25v14H6z" />
			<path fill="#c8c5bf" d="M7 10h23v11H7z" />
			<path fill="#d55542" d="M9 14h12v3H9zM9 30h6v3H9z" />
			<path fill="#535357" d="M17 30h6v3h-6zM36 29h6v5h-6z" />
		</g>
	),
	snes: (
		<g>
			<rect x="3" y="6" width="46" height="32" rx="6" fill="#9994ab" />
			<rect x="3" y="4" width="46" height="29" rx="5" fill="#c4c2cc" />
			<rect x="10" y="4" width="32" height="25" rx="5" fill="#dbd9de" />
			<rect x="13" y="10" width="26" height="5" rx="2" fill="#49494e" />
			<path fill="#7458ab" d="M9 22h8v9H9zM35 22h8v9h-8z" />
			<path fill="#736a81" d="M21 21h10v6H21zM9 34h13v3H9zM30 34h13v3H30z" />
		</g>
	),
	n64: (
		<g>
			<path fill="#484b51" stroke="#696b74" d="M4 27Q2 10 16 7H36Q49 9 48 27L45 36H7Z" />
			<rect x="10" y="10" width="32" height="14" rx="6" fill="#5d616b" />
			<path fill="#17191c" d="M13 12h26v4H13zM6 27h40v8H6z" />
			<g fill="#707078">
				<circle cx="11" cy="30.5" r="3" />
				<circle cx="19" cy="30.5" r="3" />
				<circle cx="33" cy="30.5" r="3" />
				<circle cx="41" cy="30.5" r="3" />
			</g>
			<path fill="#62b48b" d="M24 27h4v6h-4z" />
			<path fill="#f06049" d="M11 21h6v3h-6z" />
		</g>
	),
	psx: (
		<g>
			<rect x="3" y="7" width="46" height="31" rx="4" fill="#87898c" />
			<rect x="3" y="5" width="46" height="28" rx="4" fill="#c5c4c0" />
			<circle cx="26" cy="19" r="13" fill="#d7d7d2" stroke="#a4a5a1" />
			<circle cx="9" cy="24" r="3" fill="#89989a" />
			<circle cx="43" cy="24" r="3" fill="#a2a4a3" />
			<path fill="#77787b" d="M9 33h14v4H9zM29 33h14v4H29z" />
			<path fill="#ba5142" d="M24 15h4v7h-4z" />
			<path fill="#4c929c" d="M20 21h12v2H20z" />
		</g>
	),
	gb: (
		<g>
			<path d="M14 2h24v31q0 8-8 8H14z" fill="#d0cbb8" />
			<rect x="16" y="5" width="20" height="16" rx="3" fill="#6e6f69" />
			<rect x="20" y="7" width="12" height="11" fill="#afbd72" />
			<path stroke="#393a38" strokeWidth="3" d="M20 24v8m-4-4h8" />
			<g fill="#972956">
				<circle cx="30" cy="29" r="2.2" />
				<circle cx="35" cy="26" r="2.2" />
			</g>
			<path stroke="#797775" d="M23 36l3-1m2 1 3-1" />
		</g>
	),
	gba: (
		<g>
			<rect x="2" y="8" width="48" height="26" rx="10" fill="#7971b9" />
			<rect x="14" y="7" width="24" height="28" rx="4" fill="#5d5896" />
			<rect x="15" y="10" width="22" height="22" rx="3" fill="#2d2e49" />
			<rect x="17" y="12" width="18" height="16" rx="1" fill="#a9bec7" />
			<path stroke="#d0d0d2" strokeWidth="3" d="M9 16v9m-4-4h8" />
			<g fill="#ddd">
				<circle cx="42" cy="22" r="2.1" />
				<circle cx="46" cy="19" r="2.1" />
			</g>
		</g>
	),
	gamecube: (
		<g>
			<rect x="8" y="7" width="36" height="32" rx="4" fill="#5d4d9e" />
			<rect x="8" y="4" width="36" height="19" rx="5" fill="#8674c3" />
			<ellipse cx="26" cy="13.5" rx="11.5" ry="8" fill="#252534" />
			<ellipse cx="26" cy="13" rx="6" ry="4" stroke="#696384" />
			<rect x="10" y="24" width="32" height="9" rx="3" fill="#c5c0c1" />
			<g fill="#242334">
				<circle cx="14" cy="28.5" r="3" />
				<circle cx="22" cy="28.5" r="3" />
				<circle cx="30" cy="28.5" r="3" />
				<circle cx="38" cy="28.5" r="3" />
			</g>
		</g>
	),
	genesis: (
		<g>
			<rect x="3" y="7" width="46" height="30" rx="5" fill="#393a40" stroke="#66666b" />
			<ellipse cx="25" cy="20" rx="17" ry="14" fill="#242327" stroke="#55565c" />
			<rect x="12" y="14" width="26" height="5" fill="#6c6765" />
			<rect x="13" y="15" width="24" height="3" fill="#141417" />
			<path fill="#db4c45" d="M20 23h10v2H20zM7 29h7v3H7z" />
			<path fill="#8f8c83" d="M43 12h2v17h-2z" />
		</g>
	),
	"3do": (
		<g>
			<path d="M10 7h32l7 10v19H3V17z" fill="#454850" stroke="#696c75" />
			<path d="M10 7h32l7 10H3z" fill="#696d78" />
			<rect x="7" y="19" width="38" height="11" rx="2" fill="#252932" />
			<path d="M12 22h23v4H12zM8 32h15v2H8z" fill="#909198" />
			<path d="M35 11h3m2 0h3" stroke="#7eb3a2" />
			<circle cx="41" cy="24" r="2" fill="#cd6c61" />
		</g>
	),
	amiga: (
		<g>
			<path d="M8 8h36l5 25H3z" fill="#ded8c6" stroke="#ada58e" />
			<path d="M8 12h36m-34 3h32" stroke="#b6ae9d" />
			<path d="M9 18h34l3 11H6z" fill="#9f9a8e" />
			<path d="M12 20h21m3 0h5M11 23h22m3 0h6M10 26h8m2 0h12m5 0h6" stroke="#f1e8d5" />
			<path d="M42 9h3m-2 2h3" stroke="#789879" />
		</g>
	),
	amstradcpc: (
		<g>
			<path d="M6 10h40l4 24H2z" fill="#51545c" stroke="#777a83" />
			<path d="M7 12h38v4H7z" fill="#70737d" />
			<path d="M7 18h25v12H5z" fill="#272a32" />
			<path d="M8 20h21M7 23h22M7 26h7m2 0h13" stroke="#9698a1" />
			<rect x="34" y="18" width="11" height="8" rx="1" fill="#303643" stroke="#828491" />
			<path d="M34 28h4v3h-4z" fill="#ce665e" />
			<path d="M40 28h5v3h-5z" fill="#67aeb4" />
		</g>
	),
	atari800: (
		<g>
			<path d="M8 8h36l5 26H3z" fill="#c2b298" stroke="#aa9c84" />
			<path d="M9 10h34v7H9z" fill="#6b5a4e" />
			<path d="M12 12h19v3H12z" fill="#312b29" />
			<path d="M8 19h26v11H6z" fill="#51423b" />
			<path d="M9 21h23M8 24h24M8 27h6m2 0h16" stroke="#9a8270" />
			<path d="M37 20h5m-5 4h6m-6 4h7" stroke="#ede1cc" />
		</g>
	),
	atarist: (
		<g>
			<path d="M7 10h38l5 25H2z" fill="#c1c5c7" stroke="#959ca3" />
			<path d="m31 13 3-2m1 3 3-3m1 3 3-3m1 3 3-3" stroke="#747d85" />
			<path d="M8 16h24v14H5zM35 19h9l3 11H35z" fill="#7d858f" />
			<path d="M9 19h21M8 22h22M7 25h23M13 28h13m11-7h7m-6 3h7m-7 3h7" stroke="#d5d8db" />
			<path d="M7 12h3v2H7z" fill="#83b190" />
		</g>
	),
	c64: (
		<g>
			<path d="M8 9h36l5 17v7H3v-7z" fill="#b59d7d" stroke="#907962" />
			<path d="M9 11h34l2 7H7z" fill="#d4bd99" />
			<path d="M8 20h36l3 10H5z" fill="#55443d" />
			<path d="M10 22h32M9 24h34M8 27h10m3 0h13m3 0h7" stroke="#a08268" />
			<path d="M10 13h2m1 0h2" stroke="#d5685e" />
			<path d="M12 15h3" stroke="#719bb4" />
			<circle cx="40" cy="14" r="1.4" fill="#dc6c58" />
		</g>
	),
	zxspectrum: (
		<g>
			<rect x="5" y="10" width="42" height="24" rx="3" fill="#555861" stroke="#81848d" />
			<path d="M8 15h36v16H8z" fill="#353842" />
			<path d="M10 18h30m-30 3h30m-30 3h26m-26 3h25" stroke="#91939b" />
			<path d="m36 32 7-7" stroke="#e85e62" />
			<path d="m39 32 6-6" stroke="#eac072" />
			<path d="m42 32 4-4" stroke="#8fb476" />
			<path d="m45 32 2-2" stroke="#6ea5cf" />
		</g>
	),
	msx: (
		<g>
			<path d="M8 8h36l5 26H3z" fill="#4d525d" stroke="#757c86" />
			<path d="M9 10h34v7H9z" fill="#aaaeb2" />
			<path d="M14 12h20v3H14z" fill="#292d39" />
			<path d="M8 19h36l2 11H6z" fill="#292e39" />
			<path d="M9 21h24M8 24h25M9 27h5m2 0h15" stroke="#c2c7cd" />
			<path d="M36 21h7m-7 3h8" stroke="#82abcc" />
			<path d="M36 27h8" stroke="#df8071" />
		</g>
	),
	msx2: (
		<g>
			<path d="M7 8h38l4 24-4 3H6l-3-3z" fill="#b2aea5" stroke="#89877e" />
			<path d="M8 9h36l1 9H7z" fill="#d2cdc0" />
			<rect x="10" y="12" width="17" height="4" rx="1" fill="#4a4d55" />
			<path d="M34 11h9v5h-9z" fill="#787f8b" />
			<path d="M8 19h27v13H6z" fill="#474954" />
			<path d="M10 22h22M9 25h23M9 28h6m2 0h15" stroke="#acb1bc" />
			<path d="M38 22h7v2h-7zm0 6h8v3h-8z" fill="#7e848b" />
			<circle cx="40" cy="21" r="1.3" fill="#8eb797" />
		</g>
	),
	msx2plus: (
		<g>
			<path d="M7 8h37l6 22-4 6H6l-4-6z" fill="#4c5262" stroke="#828998" />
			<path d="M8 9h35l2 8H6z" fill="#6e778d" />
			<path d="M12 12h18v3H12zM37 11h6v4h-6z" fill="#333846" />
			<path d="M6 19h28l1 10H4zM37 19h8l2 10H37z" fill="#303745" />
			<path d="M8 21h23M7 24h25M7 27h8m3 0h14m7-6h5m-5 3h5m-5 3h6" stroke="#939cac" />
			<path d="M7 32h38" stroke="#83a2bb" />
			<circle cx="8" cy="13" r="1.2" fill="#d98b77" />
		</g>
	),
	msxturbor: (
		<g>
			<path d="M7 7h37l6 25-3 4H5l-3-4z" fill="#a3a8ac" stroke="#828b92" />
			<path d="M8 8h35l2 9H6z" fill="#d1d4d2" />
			<path d="M10 11h11v3H10zM29 11h13l1 5H29z" fill="#435464" />
			<path d="M8 19h29l1 13H5z" fill="#464e5b" />
			<path d="M9 22h25M8 25h26M8 28h9m3 0h15" stroke="#b6bdc3" />
			<path d="M40 20h5m-5 4h6m-6 4h7" stroke="#6d7883" />
			<circle cx="24" cy="12.5" r="1.4" fill="#77af92" />
		</g>
	),
	atari2600: (
		<g>
			<path d="M8 9h36l5 16v11H3V25z" fill="#55504b" stroke="#7a7066" />
			<path d="M8 9h36l5 16H3z" fill="#414044" />
			<path d="M9 13h34m-34 3h34m-35 3h36" stroke="#706a68" />
			<path d="M5 25h42v9H5z" fill="#9a6242" />
			<path d="M8 28h36m-35 3h34" stroke="#bb8960" />
			<path d="M19 14h14v5H19z" fill="#222124" />
			<path d="M10 22h3m2 0h3m16 0h3m2 0h3" stroke="#c7bdb1" />
		</g>
	),
	atari5200: (
		<g>
			<path d="M12 7h28l9 14v15H3V21z" fill="#51535a" stroke="#777981" />
			<path d="M12 7h28l9 14H3z" fill="#646771" />
			<rect x="17" y="10" width="18" height="8" rx="2" fill="#2c2e36" />
			<path d="M4 24h44v5H4z" fill="#c2c5c7" />
			<path d="M9 31h6v3H9zM18 31h6v3h-6zM28 31h6v3h-6zM37 31h6v3h-6z" fill="#31323a" />
			<circle cx="42" cy="26.5" r="1.5" fill="#d16b60" />
		</g>
	),
	atari7800: (
		<g>
			<path d="M7 9h38l5 16v9H2v-9z" fill="#555760" stroke="#777b85" />
			<path d="M7 9h38l4 12H3z" fill="#717581" />
			<rect x="15" y="12" width="22" height="5" rx="1" fill="#272a33" />
			<path d="M3 24h46v5H3z" fill="#b9bfc3" />
			<path d="M8 26h16" stroke="#d36e68" />
			<path d="M34 25h4v3h-4zM41 25h4v3h-4z" fill="#545860" />
		</g>
	),
	jaguar: (
		<g>
			<path d="M3 29c0-12 8-21 23-21s23 9 23 21l-6 6H9z" fill="#474a54" stroke="#6e717b" />
			<path d="M7 25c3-10 10-15 19-15s16 5 19 15l-8-3H15z" fill="#686d78" />
			<path d="M17 16h18v5H17zM13 27h26v7H13z" fill="#282b35" />
			<path d="m9 24 5 1m24 0 5-1m-24 5h14" stroke="#cf6568" />
		</g>
	),
	lynx: (
		<g>
			<path d="M4 12l5-4h34l5 4v18l-5 5H9l-5-5z" fill="#555a63" stroke="#808591" />
			<rect x="14" y="11" width="24" height="20" rx="3" fill="#2d323d" />
			<rect x="17" y="14" width="18" height="14" rx="1" fill="#a8b890" />
			<path d="M9 17v8m-3-4h6" stroke="#b8bec2" />
			<path d="M42 15h3v5h-3zM42 22h3v5h-3z" fill="#df9069" />
		</g>
	),
	coleco: (
		<g>
			<path d="M7 8h38l4 9v19H3V17z" fill="#50525b" stroke="#767a86" />
			<path d="M8 11h36m-37 3h38m-39 3h40" stroke="#777984" />
			<path d="M6 23h40v10H6z" fill="#a8a9ac" />
			<path d="M9 25h13v6H9zM30 25h13v6H30z" fill="#32353d" />
			<path d="M22 19h8v3h-8z" fill="#21232b" />
		</g>
	),
	intellivision: (
		<g>
			<rect x="3" y="8" width="46" height="27" rx="3" fill="#a07d56" stroke="#7d6148" />
			<path d="M16 9h20v25H16z" fill="#d2b992" />
			<path d="M19 13h14v5H19zM19 23h14v4H19z" fill="#736950" />
			<rect x="6" y="11" width="8" height="19" rx="2" fill="#5a4c48" />
			<rect x="38" y="11" width="8" height="19" rx="2" fill="#5a4c48" />
			<path d="M8 14h4m-4 3h4m28-3h4m-4 3h4" stroke="#cdb694" />
			<circle cx="10" cy="24" r="2.7" fill="#e0bc71" />
			<circle cx="42" cy="24" r="2.7" fill="#e0bc71" />
		</g>
	),
	odyssey2: (
		<g>
			<path d="M8 8h36l5 26H3z" fill="#555761" stroke="#7b7c87" />
			<path d="M7 17h38l4 16H3z" fill="#a5a6a9" />
			<rect x="16" y="10" width="19" height="5" rx="1" fill="#272c35" />
			<path d="M10 20h32l2 9H8z" fill="#4d4e58" />
			<path d="M11 22h30M10 25h32M14 28h24" stroke="#c4c5c8" />
			<circle cx="42" cy="13" r="1.4" fill="#dc826a" />
		</g>
	),
	vectrex: (
		<g>
			<path d="M13 2h26l3 31H10z" fill="#555a67" stroke="#747b87" />
			<rect x="15" y="5" width="22" height="24" rx="4" fill="#263038" />
			<path d="m26 9 7 8-7 8-7-8zm0 0v16m-7-8h14" fill="none" stroke="#99d6b8" />
			<path d="M8 33h36v7H8z" fill="#767b85" />
			<path d="M17 37v-4" stroke="#303641" />
			<circle cx="17" cy="33" r="2" fill="#b0b4bc" />
			<path d="M26 36h3v2h-3zM32 36h3v2h-3zM38 36h3v2h-3z" fill="#454851" />
		</g>
	),
	dreamcast: (
		<g>
			<path d="M8 7h36l4 27-5 4H9l-5-4z" fill="#a5a7a6" />
			<rect x="6" y="5" width="40" height="29" rx="7" fill="#e2e0da" stroke="#aeb1b2" />
			<circle cx="26" cy="19" r="12" fill="#eeeae3" stroke="#b7b8b8" />
			<path d="M26 14a5 5 0 1 1-5 5 3 3 0 1 0 5-2" fill="none" stroke="#d98161" />
			<path d="M10 31h32v4H10z" fill="#747a80" />
			<path d="M13 33h3m4 0h3m6 0h3m4 0h3" stroke="#252b35" />
		</g>
	),
	saturn: (
		<g>
			<path d="M9 7h34l6 22-3 8H6l-3-8z" fill="#484b56" stroke="#707582" />
			<rect x="6" y="7" width="40" height="25" rx="7" fill="#626672" />
			<ellipse cx="26" cy="18" rx="14" ry="10" fill="#353945" stroke="#838791" />
			<path d="M23 17h6v3h-6z" fill="#899bad" />
			<path d="M7 29h38v6H7z" fill="#2d303b" />
			<path d="M11 32h10m10 0h10" stroke="#8d909b" />
		</g>
	),
	sg1000: (
		<g>
			<path d="M7 11h38l4 24H3z" fill="#d8d8d0" stroke="#a3a8ae" />
			<path d="M8 12h36v7H8z" fill="#5689b7" />
			<rect x="16" y="14" width="20" height="5" rx="1" fill="#303748" />
			<path d="M9 22h32v7H9z" fill="#edf0ed" />
			<path d="M9 31h13v3H9zM35 31h8v3h-8z" fill="#858b94" />
			<circle cx="38" cy="24" r="2" fill="#cf7866" />
		</g>
	),
	sms: (
		<g>
			<path d="M10 9h32l7 14v12H3V23z" fill="#484c56" stroke="#747985" />
			<path d="M10 9h32l7 14H3z" fill="#c65d56" />
			<path d="M13 12h27l3 7H9z" fill="#524953" />
			<path d="M17 14h18v3H17zM4 27h44v6H4z" fill="#30333e" />
			<path d="M11 30h11m8 0h11" stroke="#9da1aa" />
		</g>
	),
	gamegear: (
		<g>
			<rect x="2" y="7" width="48" height="29" rx="7" fill="#555965" stroke="#747b85" />
			<rect x="13" y="9" width="26" height="24" rx="4" fill="#2c3240" />
			<rect x="16" y="12" width="20" height="16" rx="2" fill="#9bbec0" />
			<path d="M8 17v8m-4-4h8" stroke="#b6bbc4" />
			<circle cx="43" cy="24" r="2.4" fill="#587fa8" />
			<circle cx="46" cy="19" r="2.4" fill="#879bb2" />
			<path d="M17 31h4m2 0h4m2 0h4" stroke="#cd8271" />
		</g>
	),
	segacd: (
		<g>
			<rect x="3" y="20" width="46" height="17" rx="4" fill="#484d58" stroke="#737985" />
			<rect x="8" y="24" width="35" height="8" rx="2" fill="#252936" />
			<rect x="9" y="8" width="34" height="16" rx="4" fill="#666975" stroke="#818591" />
			<ellipse cx="26" cy="16" rx="12" ry="6" fill="#373b46" />
			<path d="M18 15h16v3H18z" fill="#9fa0a8" />
			<path d="M16 28h16" stroke="#aeb6c3" />
			<circle cx="39" cy="28" r="1.6" fill="#7bc6ab" />
		</g>
	),
	sega32x: (
		<g>
			<rect x="3" y="22" width="46" height="15" rx="4" fill="#4e515d" stroke="#767c88" />
			<path d="M20 20h12v8H20z" fill="#31343f" />
			<path d="M12 6h28l4 7-5 8H13l-5-8z" fill="#6f7380" stroke="#8c8f99" />
			<path d="M14 10h24l2 4H12z" fill="#292d38" />
			<path d="M18 17h16" stroke="#d89b69" />
			<path d="M9 31h11m12 0h11" stroke="#a8abb1" />
		</g>
	),
	gbc: (
		<g>
			<path d="M13 3h26v27q0 10-10 10H13z" fill="#69a8a1" stroke="#518782" />
			<rect x="16" y="6" width="20" height="17" rx="4" fill="#353e48" />
			<rect x="19" y="8" width="14" height="11" rx="1" fill="#bebc91" />
			<path d="M18 25v8m-4-4h8" stroke="#303945" />
			<circle cx="29" cy="31" r="2.2" fill="#522f70" />
			<circle cx="34" cy="28" r="2.2" fill="#522f70" />
			<path d="M26 36h7" stroke="#376f69" />
		</g>
	),
	nds: (
		<g>
			<rect x="7" y="2" width="38" height="19" rx="4" fill="#c1c7ce" stroke="#8c959f" />
			<rect x="7" y="22" width="38" height="19" rx="4" fill="#c1c7ce" stroke="#8c959f" />
			<path d="M9 19h34v5H9z" fill="#a2adb9" />
			<rect x="15" y="5" width="22" height="13" rx="2" fill="#374454" />
			<rect x="17" y="7" width="18" height="9" fill="#acc8d2" />
			<rect x="15" y="25" width="22" height="13" rx="2" fill="#374454" />
			<rect x="17" y="27" width="18" height="9" fill="#c1d3b8" />
			<path d="M11 28v7m-3.5-3.5h7" stroke="#647181" />
			<circle cx="40" cy="30" r="1.3" fill="#748398" />
			<circle cx="42" cy="33" r="1.3" fill="#748398" />
		</g>
	),
	switch: (
		<g>
			<rect x="10" y="7" width="32" height="29" rx="3" fill="#555c68" stroke="#78838f" />
			<rect x="13" y="10" width="26" height="23" rx="2" fill="#293344" />
			<path d="M15 12h22v19H15z" fill="#485c70" />
			<path d="M12 7H7a5 5 0 0 0-5 5v19a5 5 0 0 0 5 5h5z" fill="#5caec9" />
			<path d="M40 7h5a5 5 0 0 1 5 5v19a5 5 0 0 1-5 5h-5z" fill="#d97170" />
			<circle cx="7" cy="15" r="2.4" fill="#333946" />
			<circle cx="45" cy="27" r="2.4" fill="#333946" />
			<path d="M7 23v5m-2.5-2.5h5m35.5-12v5m-2.5-2.5h5" stroke="#3e4250" />
		</g>
	),
	switch2: (
		<g>
			<rect x="8" y="5" width="36" height="33" rx="4" fill="#454b55" stroke="#838b96" />
			<rect x="11" y="7" width="30" height="29" rx="2" fill="#202735" />
			<rect x="13" y="9" width="26" height="25" rx="1" fill="#4a6276" />
			<path d="M14 10h19L14 27z" fill="#5e7688" />
			<path
				d="M10 5H7a5 5 0 0 0-5 5v23a5 5 0 0 0 5 5h3zm32 0h3a5 5 0 0 1 5 5v23a5 5 0 0 1-5 5h-3z"
				fill="#343a44"
				stroke="#6d7784"
			/>
			<circle cx="6.5" cy="14" r="2.8" fill="#212a36" stroke="#76c7d9" />
			<circle cx="45.5" cy="26" r="2.8" fill="#212a36" stroke="#e29076" />
			<path d="M6.5 21v6m-3-3h6m36-11v6m-3-3h6" stroke="#acb4bd" />
			<rect x="44" y="31" width="3" height="3" rx="0.5" fill="#b6b1ae" />
			<path d="M11 32v4m30-4v4" stroke="#e29076" />
			<path d="M11 7v4" stroke="#76c7d9" />
		</g>
	),
	gameandwatch: (
		<g>
			<rect x="3" y="8" width="46" height="27" rx="5" fill="#d3b47b" stroke="#a1855f" />
			<path d="M5 13h42v17H5z" fill="#e5cc98" />
			<rect x="12" y="11" width="28" height="20" rx="3" fill="#846661" />
			<rect x="15" y="14" width="22" height="14" rx="1" fill="#b2bc92" />
			<path d="M19 25h14m-9-3 3-3 3 3" fill="none" stroke="#5c6d59" />
			<circle cx="21" cy="18" r="1.5" fill="#5c6d59" />
			<circle cx="31" cy="17" r="1.5" fill="#5c6d59" />
			<circle cx="7.5" cy="25" r="2.7" fill="#a44846" />
			<circle cx="44.5" cy="25" r="2.7" fill="#a44846" />
			<path d="M6 14h3m34 0h3m-24 19h8" stroke="#a48560" />
		</g>
	),
	supergameboy: (
		<g>
			<path d="M13 10h26l5 6v20H8V16z" fill="#a5a3af" stroke="#747483" />
			<path d="M13 10h26l4 7H9z" fill="#c2c0ca" />
			<path d="M14 17h24v19H14z" fill="#d8d7db" />
			<rect x="17" y="4" width="18" height="12" rx="2" fill="#bdb9ad" stroke="#908d87" />
			<rect x="20" y="7" width="12" height="6" rx="1" fill="#768b7b" />
			<path d="M12 16h28m-22 15h16" stroke="#6c6c79" />
			<path d="M18 21h16v7H18z" fill="#797298" />
			<path d="M21 23h4v3h-4z" fill="#c1b3d2" />
			<path d="M27 23h4v3h-4z" fill="#a9b988" />
		</g>
	),
	pokemonmini: (
		<g>
			<path d="M13 4h26v29q0 6-6 6H13q-3 0-3-3V7q0-3 3-3z" fill="#a1cbb0" stroke="#76998a" />
			<rect x="14" y="7" width="21" height="15" rx="4" fill="#5b8276" />
			<rect x="17" y="9" width="15" height="10" rx="1" fill="#d5d8a0" />
			<path d="M18 25v9m-4.5-4.5h9" stroke="#486969" />
			<circle cx="28" cy="32" r="2" fill="#f1ecda" />
			<circle cx="33" cy="28" r="2" fill="#f1ecda" />
			<path d="M29 36h8" stroke="#779b87" />
		</g>
	),
	snesmsu1: (
		<g>
			<rect x="4" y="11" width="39" height="26" rx="5" fill="#9690aa" />
			<rect x="4" y="8" width="39" height="24" rx="5" fill="#c9c8d3" />
			<rect x="11" y="12" width="25" height="5" rx="2" fill="#57576b" />
			<path d="M8 23h8v7H8zM31 23h8v7h-8z" fill="#8271af" />
			<path d="M11 33h10v3H11zM26 33h10v3H26z" fill="#626073" />
			<path d="M40 9v12m0-12 8-3v11" fill="none" stroke="#536f98" strokeWidth="2" />
			<circle cx="37.5" cy="21" r="2.6" fill="#536f98" />
			<circle cx="45.5" cy="17" r="2.6" fill="#536f98" />
		</g>
	),
	satellaview: (
		<g>
			<path d="M7 24h38l4 12H3z" fill="#9ea3af" stroke="#858e9f" />
			<path d="M10 14h32v13H10z" fill="#babac8" />
			<rect x="9" y="11" width="34" height="13" rx="4" fill="#d7d6db" />
			<path d="M15 14h22v3H15zM8 32h36v3H8z" fill="#687081" />
			<path d="M11 20h8v4h-8zM33 20h8v4h-8z" fill="#917fb4" />
			<path d="M28 4q7 1 10-3-1 7-8 9z" fill="#8e83aa" />
			<path d="m32 7-3 5M16 29h20" stroke="#757392" />
		</g>
	),
	pce: (
		<g>
			<path d="M6 13h40l3 20H3z" fill="#525762" stroke="#797e87" />
			<rect x="7" y="10" width="38" height="19" rx="4" fill="#656b77" />
			<rect x="15" y="13" width="22" height="8" rx="1" fill="#2e3440" />
			<path d="M17 15h18v3H17z" fill="#999ca4" />
			<path d="M8 24h5v5H8zM38 24h5v5h-5z" fill="#cc7661" />
			<path d="M20 30h12v3H20z" fill="#393f4b" />
		</g>
	),
	pcecd: (
		<g>
			<rect x="3" y="10" width="46" height="25" rx="4" fill="#aeb0ae" stroke="#92979a" />
			<rect x="5" y="8" width="42" height="22" rx="4" fill="#d6d6cd" />
			<rect x="8" y="13" width="14" height="12" rx="2" fill="#eeece0" />
			<path d="M10 16h10v4H10z" fill="#7c8185" />
			<ellipse cx="34" cy="19" rx="10" ry="9" fill="#b2b7b8" stroke="#929eaa" />
			<circle cx="34" cy="19" r="2.7" fill="#dbded9" />
			<path d="M9 32h13v2H9z" fill="#797f83" />
			<circle cx="42" cy="32" r="1.5" fill="#c27061" />
		</g>
	),
	pcfx: (
		<g>
			<path d="m15 5 6-3h15l4 5v29l-5 4H15z" fill="#b4b9bd" stroke="#939ca2" />
			<path d="M16 5h18v32H16z" fill="#e3e2d9" />
			<path d="M19 8h12v5H19zM19 15h12v4H19z" fill="#a7afb5" />
			<path d="M23 20h4v6h-4z" fill="#8298a1" />
			<path d="M19 29h6v4h-6zM27 29h4v4h-4z" fill="#535d68" />
			<path d="M36 10h2m-2 4h2m-2 4h2" stroke="#8b959d" />
		</g>
	),
	supergrafx: (
		<g>
			<path d="M8 8h36l6 13-4 15H6L2 21z" fill="#4d5461" stroke="#737d8a" />
			<path d="M11 10h30l4 11H7z" fill="#6c7482" />
			<path d="M15 12h22v7H15z" fill="#343a46" />
			<path d="M9 23h34M8 26h36M8 29h36" stroke="#858e9a" />
			<path d="M20 31h12v4H20z" fill="#333a46" />
			<circle cx="41" cy="32" r="1.5" fill="#6fc6a6" />
		</g>
	),
	virtualboy: (
		<g>
			<path d="M8 8h36l4 8-5 10H9L4 16z" fill="#c36a6c" stroke="#8e4f5a" />
			<path d="M9 12h34l2 8-5 4H12l-5-4z" fill="#583842" />
			<rect x="12" y="15" width="11" height="7" rx="3" fill="#272b36" />
			<rect x="29" y="15" width="11" height="7" rx="3" fill="#272b36" />
			<path d="M24 25h4v10h-4zM18 37l6-6h4l6 6h5v3H13v-3z" fill="#696875" />
		</g>
	),
	wonderswan: (
		<g>
			<path d="M4 9h44v24H4l-2-4V13z" fill="#bfbdc9" stroke="#9292a4" />
			<rect x="13" y="11" width="27" height="20" rx="2" fill="#646679" />
			<rect x="16" y="13" width="21" height="16" rx="1" fill="#b8c3a0" />
			<path d="M8 13v7m-3.5-3.5h7M8 23v7m-3.5-3.5h7" stroke="#646879" />
			<circle cx="44" cy="24" r="2" fill="#8176a0" />
			<circle cx="46" cy="19" r="2" fill="#8176a0" />
		</g>
	),
	ngp: (
		<g>
			<rect x="3" y="9" width="46" height="26" rx="10" fill="#848db8" stroke="#697298" />
			<rect x="13" y="10" width="26" height="23" rx="4" fill="#4a567a" />
			<rect x="16" y="13" width="20" height="17" rx="1" fill="#b6c1ac" />
			<circle cx="8.5" cy="22" r="3.7" fill="#373e62" stroke="#a9b3d4" />
			<circle cx="43" cy="23" r="2" fill="#d4a0a8" />
			<circle cx="46" cy="19" r="2" fill="#d4a0a8" />
		</g>
	),
	neogeo: (
		<g>
			<path d="M6 9h40l4 19-4 7H6l-4-7z" fill="#4d4e55" stroke="#727580" />
			<path d="M8 11h36l2 13H6z" fill="#343743" />
			<rect x="11" y="14" width="30" height="6" rx="1" fill="#232730" />
			<path d="M15 16h22" stroke="#8c8b8b" />
			<path d="M7 27h38v4H7z" fill="#b29964" />
			<path d="M12 31h8v3h-8zM32 31h8v3h-8z" fill="#242731" />
		</g>
	),
	neogeocd: (
		<g>
			<rect x="4" y="7" width="44" height="30" rx="5" fill="#535763" stroke="#7a7e89" />
			<circle cx="26" cy="19" r="12" fill="#3b3e4a" stroke="#858894" />
			<circle cx="26" cy="19" r="5" fill="#60636f" />
			<path d="M8 31h36v4H8z" fill="#292c37" />
			<path d="M11 33h8m14 0h8m-15-15h4" stroke="#c2aa75" />
		</g>
	),
	psp: (
		<g>
			<rect x="2" y="8" width="48" height="27" rx="11" fill="#555963" stroke="#7c8290" />
			<rect x="11" y="10" width="30" height="22" rx="3" fill="#252b39" />
			<rect x="13" y="12" width="26" height="17" rx="1" fill="#738c9d" />
			<path d="M15 14h14l-9 4h-5z" fill="#9aafba" />
			<path d="M7 15v8m-3-4h6" stroke="#c3c7ce" />
			<circle cx="8" cy="28" r="2" fill="#a7adb9" />
			<g fill="#c2cad1">
				<circle cx="45" cy="16" r="1.4" />
				<circle cx="42" cy="20" r="1.4" />
				<circle cx="48" cy="20" r="1.4" />
				<circle cx="45" cy="24" r="1.4" />
			</g>
		</g>
	),
	fbneo: arcadeCabinet("#51676d", "#7faca4", "#a8dac3"),
	mame2003: arcadeCabinet("#625b80", "#ac98c6", "#c7cce9"),
	doom: desktopGame(
		"#af9487",
		"#482c36",
		<path d="M18 21c-2-5 1-7 4-10 0 3 2 4 3 1 3 2 6 5 4 9z" fill="#db8366" />,
	),
	quake: desktopGame(
		"#929aaa",
		"#323b50",
		<path d="M24 11a5 5 0 0 0 0 10m2-10a5 5 0 0 1 0 10m-1-11v13" fill="none" stroke="#d5b480" />,
	),
	xbox: (
		<g>
			<path d="M5 8h42l3 23-4 6H6l-4-6z" fill="#4b505d" stroke="#737987" />
			<path d="m7 10 19 9 19-9-9 13 9 8-19-5-19 5 9-8z" fill="#666d79" />
			<circle cx="26" cy="21" r="5" fill="#71a95f" stroke="#9dc880" />
			<path d="M8 32h36v4H8z" fill="#2c313c" />
			<path d="M11 34h6m3 0h5m2 0h5m3 0h6" stroke="#8e96a2" />
		</g>
	),
	xbox360: (
		<g>
			<path d="M14 3h23c-3 10-3 27 0 37H14c3-10 3-27 0-37z" fill="#dddeda" stroke="#a0a6ac" />
			<path d="M29 5h6c-3 10-3 22 0 33h-6c-2-11-2-23 0-33z" fill="#b1b7bc" />
			<rect x="19" y="9" width="6" height="11" rx="1.6" fill="#6b747e" />
			<circle cx="23" cy="27" r="3.3" fill="#eff0e7" stroke="#79aa75" />
			<path d="M20 34h6v3h-6z" fill="#858f97" />
			<path d="M31 9h3m-3 3h2m-2 3h2m-2 3h2" stroke="#848f97" />
		</g>
	),
};
// Folder names can identify different hardware models within a single system.
export function folderSystemIcon(
	path: string,
	systems: { id: string; label: string }[],
	assignment?: string,
) {
	const normalize = (name: string) =>
		name
			.toLowerCase()
			.replaceAll("+", "plus")
			.replace(/[^a-z0-9]/g, "");
	const name = normalize(path.slice(path.lastIndexOf("/") + 1));
	const model = name === "msxplus" ? "msx2plus" : name === "gamewatch" ? "gameandwatch" : name;
	if (assignment === "msx" && (model === "msx2" || model === "msx2plus" || model === "msxturbor")) {
		return model;
	}
	if (assignment && assignment !== "ignore") return assignment;
	if (Object.hasOwn(consoles, model)) return model;
	return systems.find(
		(system) => normalize(system.label) === name && Object.hasOwn(consoles, system.id),
	)?.id;
}

export function SystemIcon({ id, compact = false }: { id: string; compact?: boolean }) {
	const icon = Object.hasOwn(consoles, id) ? consoles[id] : undefined;
	return (
		<span className={compact ? "pak-console pak-console-small" : "pak-console"} aria-hidden="true">
			{icon ? (
				<svg viewBox="0 0 52 43" aria-hidden="true">
					{icon}
				</svg>
			) : (
				<Gamepad2 strokeWidth={1.2} />
			)}
		</span>
	);
}
