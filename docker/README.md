<a name="tater-tube-server-docker-image"></a>

# Tater Tube Server on Docker and Unraid

| What you want to do | Where to start |
| --- | --- |
| Stream movies and music or play games on a paired device | [Docker Compose](../README.md#docker-compose) · [Docker run](#basic-run) · [Unraid](#unraid) |
| Share games over SMB with a file manager or console | [Enable TaterMount](#enable-tatermount) · [Set up TCP 445](#smb-networking-and-port-445) |
| Connect Sonarr or Radarr on the same Unraid host | [Fix `no route to host` on `br0`](#sonarr-or-radarr-cant-reach-the-host) |
| Use a GPU for video conversion | [GPU access](#gpu-access) |
| Run media processing on another machine | [Standalone Processor](../docs/SERVER-GUIDE.md#standalone-processor) |

## Basic run

Replace the example config path before running the command. Add a
`-v /path/to/movies:/media/movies:ro` option before the image name to
make a media folder available inside the container.

```bash
docker run -d \
  --name tater-tube-server \
  -p 8080:8080 \
  -v /path/to/config:/config \
  --restart unless-stopped \
  ghcr.io/tatertotterson/tater-tube-server:latest
```

Open `http://SERVER-IP:8080` and add your folders using their container
paths. The `/config` volume stores your settings, pairing information, saved
catalogs, logs, imports, and cache. [Add a library and pair a player](../README.md#add-a-library-and-pair-a-player)

When you update the image, reuse the `/config` volume and the same paths
inside the container. That keeps your paired players, catalog, and TaterPak
history available after the update. [Updating](../README.md#updating)

## Unraid

Create a container with the settings below. For hardware video conversion,
add the [GPU settings](#gpu-access) for your machine before starting it.

| Template setting | Example |
| --- | --- |
| Repository | `ghcr.io/tatertotterson/tater-tube-server:latest` |
| Network Type | Bridge |
| Web UI port | Host `8080` → container `8080` |
| Appdata path | `/mnt/user/appdata/tater-tube-server` → `/config` |
| Media paths | `/mnt/user/media/movies` → `/media/movies` and `/mnt/user/media/tv` → `/media/tv` |

The template can use the [Tater Tube Unraid icon](https://raw.githubusercontent.com/TaterTotterson/tater-tube-server/main/frontend/public/unraid-icon.png).

Change the **host** port if `8080` is taken in Bridge mode. For **Host**
or **Custom: br0**, use the container's listening port. To change it, set
the `PORT` environment variable. On **Custom: br0**, open the container's
own LAN IP and that port.

For SMB game sharing, see [SMB networking and port 445](#smb-networking-and-port-445).

### Game sharing on Unraid

1. In **Docker**, edit the container. Map your ROM library once, such as
   `/mnt/user/roms` to `/media/roms`. Any container path works. Keep your
   existing mapping if Game Library already scans it.
2. In **Advanced View → Extra Parameters**, add
   `--device=/dev/fuse --cap-add=SYS_ADMIN`. This automatically enables TaterMount.
3. Use an unused fixed LAN IP on **Custom: br0** if Unraid already serves SMB.
   See [SMB networking and port 445](#smb-networking-and-port-445).
   A dedicated LAN IP also lets devices on that network discover ROM Share.
4. Apply the changes and check **Game library → ROM & BIOS folders**.
   Once your library is scanned, enable the shares you want in Game Library.
   Choose **Read Only** for downloads or **Read/Write** for ROM Share uploads
   and in-place packing.

### Sonarr or Radarr can't reach the host

On Unraid **Custom: br0**, Tater Tube has its own LAN IP. If Sonarr or Radarr
uses the Unraid host's IP and Tater logs `connect: no route to host`, check
host access from the custom Docker network. These errors can occur even when
both apps open from another computer. [Docker's macvlan documentation](https://docs.docker.com/engine/network/drivers/macvlan/)

1. On a wired Unraid host, open **Settings → Docker**. Set **Host access to
   custom networks** to **Enabled** and apply. If Unraid requires stopping the
   Docker service to edit this setting, the running containers will briefly
   go offline. [Unraid Docker troubleshooting](https://docs.unraid.net/unraid-os/troubleshooting/common-issues/docker-troubleshooting/)
2. In Tater, open **Settings → Media managers → Instances** and use the
   address and published port you use to open each app from another device.
   The default ports are `7878` for Radarr and `8989` for Sonarr. If an app
   has its own fixed LAN IP, use that address.
3. Save and retry the operation. For webhook setup, confirm **Core → Tater
   Tube Server Callback URL** uses Tater's reachable LAN address, then choose
   **Setup Webhooks**.

If the error continues, open Tater's container console from the Unraid
**Docker** tab and test both URLs. Replace the sample address and ports with
your own. Any HTTP response confirms that the container reached the service.

```bash
curl -I --connect-timeout 5 http://192.168.1.10:7878/
curl -I --connect-timeout 5 http://192.168.1.10:8989/
```

## Enable TaterMount

TaterMount gives SMB clients access to your scanned game library, including
playable files inside TaterPak archives. Paired players can stream media and
download games over HTTP with the basic Docker setup. The Docker host or
Docker Desktop's Linux VM must provide `/dev/fuse`.

Starting with Server 3.0.4, providing **both** Docker permissions enables
TaterMount automatically.

| Install method | What to add |
| --- | --- |
| **Unraid** | `--device=/dev/fuse --cap-add=SYS_ADMIN` in **Docker → Edit container → Advanced View → Extra Parameters** |
| **`docker run`** | `--device=/dev/fuse --cap-add=SYS_ADMIN` before the image name |
| **Docker Compose** | The `devices` and `cap_add` settings below, under the server service |

```yaml
devices:
  - /dev/fuse:/dev/fuse
cap_add:
  - SYS_ADMIN
```

Recreate the container after changing these options. You can remove the
old `TATERMOUNT=1` setting. Use `TATERMOUNT=0` to turn off automatic mounting.
Grant `SYS_ADMIN` only when you need FUSE for your shares. Set up port 445
and enable the individual SMB shares in **Game library**.
[Docker FUSE requirements](https://docs.docker.com/engine/containers/run/#runtime-privilege-and-linux-capabilities)

## Switch

Use **Game library → Switch** to set up [Tater Foil](../docs/GAME-LIBRARY.md#switch).
The catalog uses the Server web port and the scanned ROM library. A single
read-only ROM mount is sufficient. Keep the service on a trusted LAN.

The image includes NSZ for Switch packing. Upload your own `prod.keys` file in
**Settings → Background jobs → TaterPak → Systems → Switch**. The file lives at
`/config/game-library/taterpak/.switch/prod.keys` and survives container
replacements that reuse the `/config` volume. For an environment-based setup,
mount a keys file read-only and set `TATERPAK_SWITCH_KEYS` to its absolute path
inside the container. [Switch packing and backups](../TATERPAK.md#nintendo-switch)

## ROM Share and console sharing

Set your ROM folder in **Game library → ROM & BIOS folders** and scan it.
Enable TaterMount and make TCP port 445 reachable on your LAN. Every share
has its own switch and login. [Enable TaterMount](#enable-tatermount) ·
[Set up TCP 445](#smb-networking-and-port-445)

- [ROM Share](../TATERPAK.md#rom-share) shows the library’s folder tree and
  streams playable files from TPAKs.
- [MiSTer](../docs/GAME-LIBRARY.md#mister-fpga) puts matched games under the
  supported core folders.
- [Xbox NetISO](../docs/GAME-LIBRARY.md#xbox-netiso) serves discs matched to
  **Xbox**.
- [Xbox 360 ConnectX](../docs/GAME-LIBRARY.md#xbox-360-aurora-connectx) serves
  native packages and extracted games from **Xbox 360** folders. Legacy SMB
  is limited to the configured console IP.

Existing dedicated mounts at `/mister/games`, `/xbox`, and `/xbox360/games`
still take priority for their respective shares. Remove the dedicated mapping
if you want that share to follow the Game Library catalog. Keep backups
outside any dedicated mount. The server checks for the backup folder before
exposing a raw share.

Use a read-only ROM mount for playback and downloads. Give the server write
access for in-place packing or ROM Share uploads. [Manage games in place](../TATERPAK.md#manage-games-in-place)

## ROM Share discovery

A running **ROM Share** announces the server over local IPv4 multicast. In
Finder and Linux file managers that browse SMB via mDNS, look for
**Tater Tube ROM Share**. In Windows File Explorer, turn on **Network
discovery** on your private network and open **Network**. Look for the
`tater-….local` name shown on the ROM Share screen, then open **TaterROMs**
or the share name you chose. Sign in with your ROM Share login.

Use a container with its own LAN IP, such as Unraid **Custom: br0** or a Linux
macvlan or ipvlan network that passes multicast. The clients and server must
be on the same multicast-capable IPv4 network. Ordinary Docker bridge
publishing forwards SMB traffic. For that setup, use the direct SMB address
shown on the dashboard.

Bonjour uses UDP 5353. Windows WS-Discovery uses UDP 3702 and TCP 5357 for
metadata. These and SMB’s TCP 445 belong on your private LAN. Set
`TATER_SMB_DISCOVERY=0` to turn announcements off. For a container with
multiple interfaces, set `TATER_SMB_DISCOVERY_INTERFACE` to the LAN interface
inside the container.

## SMB networking and port 445

ROM Share, MiSTer, Xbox NetISO and Xbox 360 ConnectX use TCP 445. If that
port is free on the Docker host's LAN address, publish it with the Compose
mapping below. Replace the example IP with your host's LAN IP. Keep SMB
accessible only on your private LAN.

```yaml
ports:
  - "192.168.1.10:445:445/tcp"
```

### Free port 445 on Mac or Windows

If the host already serves SMB and you can give up its existing shares,
turn off its SMB server. The computer can still connect to SMB shares
hosted elsewhere.

- **macOS** — Turn off **File Sharing** under **System Settings → General →
  Sharing**. Check for a listener with `sudo lsof -nP -iTCP:445 -sTCP:LISTEN`.
  In Docker Desktop, check **Settings → Advanced → Allow privileged port
  forwarding to external machines** if Docker rejects the LAN port mapping.
  ROM Share reads and uploads have been verified on Docker Desktop for Mac.
  [Apple File Sharing settings](https://support.apple.com/guide/mac-help/set-up-file-sharing-on-mac-mh17131/mac) ·
  [Docker Desktop port permissions](https://docs.docker.com/desktop/setup/install/mac-permission-requirements/#binding-privileged-ports)
- **Windows** — If Windows owns the port, disable the unused **Server**
  service (`LanmanServer`). If port 445 is still listening, restart Windows
  and check again with
  `Get-NetTCPConnection -LocalPort 445 -State Listen -ErrorAction SilentlyContinue`.
  A firewall rule can block incoming SMB while the port remains in use.
  Use Linux containers in Docker Desktop. Windows hosting still needs an
  end-to-end ROM Share test, including FUSE access and LAN port publishing.
  [Microsoft SMB Server guidance](https://learn.microsoft.com/en-us/windows-server/storage/file-server/smb-secure-traffic#disable-smb-server-if-unused) ·
  [Docker Desktop on Windows](https://docs.docker.com/desktop/features/wsl/)

### Keep the host's existing SMB shares

Give Tater Tube a separate LAN IP. Both addresses can then use TCP 445.

- **Unraid or native Linux** — On Unraid, select **Custom: br0** and give the
  container an unused fixed LAN IP. On other Linux hosts, use a Docker
  macvlan or ipvlan network attached to the LAN.
  [Unraid custom networking](https://docs.unraid.net/unraid-os/using-unraid-to/run-docker-containers/managing-and-customizing-containers/) ·
  [Docker macvlan and ipvlan](https://docs.docker.com/engine/network/drivers/macvlan/)
- **Mac or Windows** — Use a Linux VM with bridged networking. Select
  **Bridged** on Mac or an **External** switch in Hyper-V. Make the ROM folder
  available inside the VM, then install Docker and run Tater Tube there.
  Publish TCP 445 on the VM's LAN address and use that address to connect
  to the share.
  [Parallels bridged networking](https://kb.parallels.com/en/4948) ·
  [Hyper-V external switches](https://learn.microsoft.com/en-us/windows-server/virtualization/hyper-v/get-started/create-a-virtual-switch-for-hyper-v-virtual-machines)

## GPU access

The image includes the supported FFmpeg build. Software transcoding needs no
extra container options.

| Hardware | `docker run` flags |
| --- | --- |
| NVIDIA NVENC | `--gpus all -e NVIDIA_DRIVER_CAPABILITIES=all` |
| AMD VAAPI or Intel Quick Sync / VAAPI | `--device /dev/dri:/dev/dri` |

Recreate the container with the GPU options. In **Settings → Video
conversion**, run **Auto Detect**, confirm the encoder is **Ready**, and
select **Save**. The image grants its service user access to the mapped
DRM device groups on AMD and Intel hosts. [GPU setup for Compose and Unraid](../docs/SERVER-GUIDE.md#hardware-transcoding)

## Date and time

The container uses the Docker host's clock. Keep time synchronization enabled
on the host. The optional `TZ` environment variable changes the displayed time
zone but cannot correct an inaccurate host clock.

## Build locally

From the repository root:

```bash
docker build -f docker/Dockerfile -t tater-tube-server:dev .
```

### Image files

`Dockerfile` builds the dashboard and backend from source.
`Dockerfile.ci` uses the dashboard built by the release workflow.
`root/` contains the container startup services.
