# World Builder

World Builder is a free Windows app that makes and runs Minecraft Bedrock servers, with a blocky, kid-friendly interface. It downloads Mojang's official Bedrock Dedicated Server, sets it up, and gives you a big Start button instead of a text file and a console window.

![World Builder title screen](docs/home.png)

![A running server](docs/server.png)

![Settings in plain words](docs/settings.png)

## Features

- **Makes a server in four steps:** name and icon, how to play, which world, who can join.
- **Gives every server its own folder and icon**, plus an optional desktop icon that starts it.
- **Uses worlds you already have.** Copy one from Minecraft on the same PC, a backup, or a `.mcworld` file. The original isn't changed.
- **Has every server option in plain words,** sorted into Game, Players, Speed, Network, Fair Play and Expert. Options Mojang adds later show up too.
- **Manages players:** invite by gamertag, make someone a helper, change their game mode, heal them or send them away.
- **Magic buttons** for time, weather, difficulty, world rules and messages to everyone.
- **Installs add-ons** from `.mcpack` and `.mcaddon` files, with on and off switches.
- **Backs up by itself** before a server starts, and can go back to any backup. You can also back up while people play.
- **Updates servers to the newest version** when you choose Start, or any time with **Check for Updates**, **Update Now** or **Update All**. Worlds, settings, players and add-ons are kept, and the world is backed up first.
- **Looks after remote servers too.** Run servers in a Docker container on another computer, so they stay on when the PC is off. Parents and kids get their own logins.
- **Is hard to break.** Deleted servers move to a "Deleted Servers" folder.

## Requirements

- 64-bit Windows 10 or 11
- An internet connection to install the app and download the Minecraft server
- About 1 GB of free space during setup, plus room for your servers
- Players on Minecraft **Bedrock** Edition. Java Edition can't join.

## Install

1. Download `Install World Builder.cmd` from the [Releases page](../../releases).
2. Double-click it and wait for **Done!**
3. Open World Builder from the Start menu or desktop.

The installer has the source code inside. It downloads the official Go compiler from [go.dev](https://go.dev/dl/), verifies its checksum, builds the app on your PC, installs it for your Windows account and deletes the compiler. You don't need administrator rights.

It isn't code-signed, so Windows may show a warning. If you trust this repository, choose **More info**, then **Run anyway**. Some antivirus programs and Smart App Control may block it.

To update, close World Builder and run the newer installer. To remove the app, use **Windows Settings > Apps**. Your servers, worlds and backups stay.

## For grown-ups: first-time setup

1. Choose **Make a New Server** and follow the steps. The first time, a grown-up has to agree to the [Minecraft EULA](https://www.minecraft.net/eula) and Microsoft's privacy policy.
2. On the server's **Start** page, choose **Let Players In** and say Yes when Windows asks. This needs an administrator, once per server. It:
   - adds a Windows Firewall rule for that server, limited to your home network and Tailscale addresses
   - lets Minecraft on the same PC connect to servers on it, using [Microsoft's documented command](https://learn.microsoft.com/en-us/minecraft/creator/documents/bedrockserver/getting-started)
3. Choose **Start Server**.

New servers are invite only. Add every player's gamertag, including your own.

## Join a server

- **Same network:** in Minecraft, choose **Play** and look in the list of LAN games. Only one server at a time should be shown there; the first one you make is.
- **By address:** choose **Play > Servers > Add Server** and type the address and port from the **Start** page.
- **Same PC:** use the address `127.0.0.1`.
- **Consoles** can't add servers by address, so use the LAN list.

The first time, Minecraft asks whether you trust the server. World Builder saves the server's identity key so it only asks once.

### Friends outside your home

The simplest way is [Tailscale](https://tailscale.com/) on both computers; the **Start** page then shows the address to use.

You can also forward the server's port on your router, for both TCP and UDP. You then need to put your public address in **Settings > Network** and widen the Windows Firewall rule yourself. Keep the server invite only, and keep **Check who players are** on.

## Remote servers with Docker

World Builder Remote is a container that runs any number of Bedrock servers on a Linux computer in your home. You look after them from World Builder on your PC, with the same pages as local servers.

![Logins for a remote server](docs/logins.png)

### Set it up

You need a 64-bit Intel or AMD computer running Linux, with Docker and the Compose plugin. Mojang doesn't make its server for ARM, so a Raspberry Pi or an Apple silicon Mac won't work.

1. Download `install-worldbuilder-remote.sh` from the [Releases page](../../releases) and copy it to the Docker computer.
2. Run `bash install-worldbuilder-remote.sh` and pick a username and password for the first parent.
3. Note the **address** and **security code** it shows at the end.
4. In World Builder on your PC, choose **Remote Servers > Connect to a Server**. Type the address, check that the security code matches, and sign in.

Run a newer copy of the script to update the container. Logins, servers and worlds stay.

**From this repository or Portainer:** run `docker compose up -d --build`, or make a Portainer stack from this repository. Set `WB_USER` and `WB_PASSWORD` to choose the first login. If you leave the password empty, a random one is written to the container's log.

### Logins

| Login | May do |
| --- | --- |
| Kid | Start, stop and update servers, save backups, use Magic, help players |
| Kid who can build | Also make servers (invite only), change game and speed settings, worlds and add-ons, and send players away |
| Parent | Everything, including invites, logins, network settings, the console and deleting |

Add logins in **Remote Servers > your server > Logins**. The container checks these rules itself, not only the app.

Forgot the parent password? On the Docker computer, run this, then type a new password and press Enter:

```bash
docker exec -i worldbuilder worldbuilder set-login YourName parent
```

### Good to know

- **Home network only.** The container refuses sign-ins from outside private networks, including Tailscale. Don't forward its port on your router.
- **Host networking.** The container uses the computer's own network, because Minecraft's connection type and LAN list need it. Port 8765 (TCP) is for World Builder. Each Minecraft server uses one port, for TCP and UDP, starting at 19132. The LAN list uses UDP 7551.
- **Another Bedrock server on the same computer** can stay. World Builder picks a free port. If the other server already uses the LAN list, add the new one in Minecraft by address.
- **It runs by itself.** Servers that were on come back after a restart. Worlds are backed up once a day, and servers update while nobody is playing. Both can be turned off.
- **Everything is in the Docker volume `worldbuilder-data`.** Deleting that volume deletes your worlds and their backups. To copy the backups out: `docker cp worldbuilder:/data/backups .`
- **Sign-ins are protected.** Traffic is encrypted, passwords are stored only as salted hashes, and guessing is slowed down. World Builder remembers the container's certificate and refuses to connect if it changes.

## Good to know

- Closing World Builder stops the servers on that PC, after asking. Remote servers keep running. The world is saved first.
- Most settings are used the next time the server starts. World Builder offers a restart when one is needed.
- Turning on **Cheats** switches off achievements in that world.
- Backups go to the same folder as World Saver if you use it, otherwise `Documents\World Saver Backups`. The newest 10 automatic ones are kept for each world.
- New servers are kept in a `World Builder` folder in your user folder.
- Already have a server? Use **Settings > Add My Server**. It stays where it is.

## Project status

Version 1.2.0 adds remote servers. The container was tested with a stand-in for the Minecraft server, not yet with Mojang's real Linux server. Try it with a new world first. If something goes wrong, please [open an issue](../../issues) with the Minecraft version and the text from the **Console** page or `docker logs worldbuilder`.

## Build from source

You need [Go](https://go.dev/dl/) 1.26 or newer. The libraries are included in `third_party`.

```powershell
go test ./engine
go build -trimpath -ldflags "-s -w -H windowsgui" -o "World Builder.exe" .
```

To make new one-file installers for Windows and for Docker (needs Python 3):

```powershell
python installer/make.py "Install World Builder.cmd"
python installer/make.py install-worldbuilder-remote.sh
```

On Linux or macOS, `go run . /path/to/test/home` serves the app in a browser so you can work on the interface, and `go test ./...` runs all the tests.

| Folder or file | Contents |
| --- | --- |
| `bds.go` | Finds, downloads and updates the Minecraft server |
| `run.go` | Starts, stops and watches servers; backups |
| `servers.go`, `props.go` | Server folders, players and every option |
| `addons.go` | Behavior and resource packs |
| `web.go`, `ui/` | The interface and its actions |
| `main_windows.go`, `win_windows.go` | App window, installing, firewall and icons |
| `remote.go` | The container's side: logins, roles and encryption |
| `hosts.go` | The PC's side of remote servers |
| `Dockerfile`, `docker-compose.yml` | The container |
| `engine/` | World scanning, backup and restore, shared with World Saver |
| `installer/` | The one-file installer |

## Privacy

World Builder has no accounts, ads or tracking. It contacts Mojang to look for and download the Minecraft server. The Minecraft server is Mojang's own software and follows Microsoft's privacy policy.

## Credits

- Font: [Jersey 10](https://fonts.google.com/specimen/Jersey+10), SIL Open Font License
- App window: [go-webview2](https://github.com/jchv/go-webview2) and [go-winloader](https://github.com/jchv/go-winloader)
- Windows support: [golang.org/x/sys](https://github.com/golang/sys)

The textures, landscape and icons were made for this project. The Minecraft server isn't included; it is downloaded from Mojang.

World Builder is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft.
