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

## Good to know

- Closing World Builder stops running servers, after asking. The world is saved first.
- Most settings are used the next time the server starts. World Builder offers a restart when one is needed.
- Turning on **Cheats** switches off achievements in that world.
- Backups go to the same folder as World Saver if you use it, otherwise `Documents\World Saver Backups`. The newest 10 automatic ones are kept for each world.
- New servers are kept in a `World Builder` folder in your user folder.
- Already have a server? Use **Settings > Add My Server**. It stays where it is.

## Project status

Version 1.1.0 is new. It was tested on a Windows compatibility layer (Wine) with a stand-in for the Minecraft server, not yet with the real server on a real PC. Try it with a new world before you trust it with one you love. If something goes wrong, please [open an issue](../../issues) with your Windows version, the Minecraft version and the text from the **Console** page.

## Build from source

You need [Go](https://go.dev/dl/) 1.26 or newer. The libraries are included in `third_party`.

```powershell
go test ./engine
go build -trimpath -ldflags "-s -w -H windowsgui" -o "World Builder.exe" .
```

To make a new one-file installer (needs Python 3):

```powershell
python installer/make.py "Install World Builder.cmd"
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
