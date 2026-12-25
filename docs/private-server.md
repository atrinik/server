# A private server for friends

Friends open a link in their browser, log in, and walk through the same world as you. This page
is for one computer with Linux; the server also runs on Windows. For a first try on your own computer, see
[Try it](../README.md#try-it) instead.

## What you need

| | Why |
| --- | --- |
| A computer that stays on, and that the internet can reach | It runs the server |
| A name for it, such as `play.example.org` | Certificates are for names. The name's DNS record must lead to that computer |
| A certificate for the name | Browsers and this server refuse to send passwords without one |
| Port 443 open to that computer for **TCP and UDP** | In the firewall and, at home, as port forwarding in the router. The page uses TCP. The game uses UDP if it gets through (WebTransport), which stays smooth on a bad line, and TCP otherwise |

Some internet providers share one address between customers (CGNAT). Then nobody can reach a
server at home over IPv4, and it has to run somewhere else.

A web proxy that you already have can do the part with the certificate: see [Behind a web proxy](#behind-a-web-proxy).

## 1. The files

The server gets a user of its own, and all is in one folder, here `/srv/atrinik`:

```sh
sudo useradd --system --home-dir /srv/atrinik --shell /usr/sbin/nologin atrinik
sudo install -d -o "$USER" /srv/atrinik
sudo install -d -o atrinik -m 0700 /srv/atrinik/data
```

| | From |
| --- | --- |
| `atrinik-server` | A [release](https://github.com/atrinik/server/releases), or `go build ./cmd/atrinik-server` |
| `world.twpack` | `python3 -m tools.world_conversion` in a release of [`atrinik/content`](https://github.com/atrinik/content) |
| `page/` | [`atrinik/web-client`](https://github.com/atrinik/web-client), built as below |
| `certificate/` | Step 2 |
| `data/` | Made above. The server keeps the accounts and characters there |

For the page, first pack the art of the same content release, as the web client's README says under
"The new server". Then, in its folder `web/`:

```sh
NODE_ENV=development npx vite build --mode site --outDir /srv/atrinik/page --emptyOutDir
```

`NODE_ENV=development` is needed for now: other builds do not offer the new server yet.
Some of the art has no settled licence record, so keep the link among friends.

## 2. The certificate

Any tool that gets certificates from an authority such as Let's Encrypt will do. The server wants two files in PEM:

- the certificate **with those between it and the authority**, often called `fullchain.pem`. With
  `cert.pem` alone some browsers refuse to connect;
- its key without a password, often called `privkey.pem`.

The server must be allowed to read both, and nobody else the key. Certbot keeps its files for root only, so
let it copy them after each renewal. Save this as
`/etc/letsencrypt/renewal-hooks/deploy/atrinik` and make it executable:

```sh
#!/bin/sh
set -eu
to=/srv/atrinik/certificate
install -d -m 0755 "$to"
install -o atrinik -m 0600 "$RENEWED_LINEAGE/fullchain.pem" "$to/fullchain.pem.new"
install -o atrinik -m 0600 "$RENEWED_LINEAGE/privkey.pem" "$to/privkey.pem.new"
mv "$to/fullchain.pem.new" "$to/fullchain.pem"
mv "$to/privkey.pem.new" "$to/privkey.pem"
```

Run it once by hand for the certificate that is already there:

```sh
sudo env RENEWED_LINEAGE=/etc/letsencrypt/live/play.example.org /etc/letsencrypt/renewal-hooks/deploy/atrinik
```

The server looks once a minute and needs no restart. Its log says `certificate.renewed`, or
`certificate.unusable` and the reason, and warns once a day when less than a quarter of the certificate's time is left.

## 3. Accounts

A friend makes an account in the page with an invite code. This makes a code for one account, good for 7 days,
as the user that runs the server and from the same folder:

```sh
cd /srv/atrinik && sudo -u atrinik ./atrinik-server invite add -state data
```

Or make the account yourself; it asks for the password:

```sh
cd /srv/atrinik && sudo -u atrinik ./atrinik-server account add -state data someone
```

Both also work while the server runs.

## 4. Start

```sh
./atrinik-server serve -listen '[::]:443' -state data \
  -certificate certificate/fullchain.pem -certificate-key certificate/privkey.pem \
  -allow-origin https://play.example.org \
  -pack world.twpack -art-release v1.46.0 -page page
```

- `[::]` is every address of the computer, IPv4 and IPv6. Use `0.0.0.0` if it has no IPv6.
- `-allow-origin` is what players see in the address bar, without anything after the name. With
  a port other than 443 it has that port, too: `https://play.example.org:8443`.
- `-art-release` is the content release of the world and the art.
- UDP needs no setting: it uses the port with the same number. If something else has that port, or Windows keeps it for itself, the server does not start: choose another port, or do without
  by `-webtransport=false`.

At the start Linux may say `failed to sufficiently increase receive buffer size`. That does no harm with a few
friends. To give the server more room, put `net.core.rmem_max=7500000` and
`net.core.wmem_max=7500000` into `/etc/sysctl.d/atrinik.conf` and run `sudo sysctl --system`.

Ports below 1024 need a permission on Linux. As a service, `/etc/systemd/system/atrinik.service`:

```ini
[Unit]
Description=Atrinik server
After=network-online.target
Wants=network-online.target

[Service]
User=atrinik
WorkingDirectory=/srv/atrinik
ExecStart=/srv/atrinik/atrinik-server serve -listen [::]:443 -state data -certificate certificate/fullchain.pem -certificate-key certificate/privkey.pem -allow-origin https://play.example.org -pack world.twpack -art-release v1.46.0 -page page
AmbientCapabilities=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=/srv/atrinik/data
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
```

## 5. Invite

Send friends this link and a code, or the name and password that you made for them:

`https://play.example.org/?server=wss://play.example.org/v1/play`

They choose "New test server", log in or make an account, and then make a character. The page also tries to load the list of Classic servers and
says that it could not: a page from this server may only talk to this server.

Try the link yourself first, from outside your own network, such as on a phone without Wi-Fi.

## 6. Backups and updates

This copies all accounts and characters into a new file while the server runs. The folder must exist, and
the server's user must be allowed to write there:

```sh
cd /srv/atrinik && sudo -u atrinik ./atrinik-server backup -state data /srv/backups/atrinik-$(date +%F).db
```

The file holds login names and the hashes of passwords, so nobody else should be able to read it. The world is not in it.

To go back to a backup:

```sh
sudo sh -eu -c '
  backup=/srv/backups/atrinik-2026-12-24.db
  test -s "$backup" || { echo "There is no backup at $backup"; exit 1; }
  systemctl stop atrinik
  before=$(mktemp -d /srv/atrinik/before-XXXXXX)
  echo "What was there before goes to $before"
  mv /srv/atrinik/data/accounts/accounts.db* "$before/"
  install -o atrinik -m 0600 "$backup" /srv/atrinik/data/accounts/accounts.db
  systemctl start atrinik
'
```

If a step fails, the ones after it are left out, and the server stays stopped if it was stopped already. Before you start it
again then, `data/accounts` needs either the backup, named `accounts.db` and with no other `accounts.db*` beside it, or all the
files from the folder `before-…`. They must belong to `atrinik`. Without them the server begins with no accounts.

Update the page, the server and the world together, as in step 1: a server may refuse a page that is too old, and
reloading does not help while the same old page is in `page/`.

Make a backup before you update the server. A newer server may change the form of the file at its first
start. It then leaves a copy of the old one beside it, whose name begins with `accounts-version`, because older servers cannot read the new form.

If the log says `save.failed`, make room on the disk and **leave the server running** until it says
`save.works`. What players have done since is only in its memory.

## Behind a web proxy

The proxy has the certificate, and the server listens for nobody else. In step 4, replace `-listen` and the two
files of the certificate; the rest stays, also the page's address with `https`:

```sh
-listen 127.0.0.1:13327 -proxy 127.0.0.1
```

If the proxy runs on another computer or in a container, `-proxy` is the address it connects from, and `-listen`
an address that it can reach. Everything between them, passwords included, is then readable on the way,
so use this only within a network of your own. The log warns about it at every start.

The proxy must

- pass on `Host` unchanged, or the page and the pieces of the world are refused (403);
- write the player's address into `X-Forwarded-For` itself. One that passes on what the browser wrote there lets
  players get around the limits;
- pass on WebSockets. The game only uses those behind a proxy, so UDP need not be open.

Caddy does all of that by itself:

```
play.example.org {
	reverse_proxy 127.0.0.1:13327
}
```

nginx has to be told:

```nginx
location / {
    proxy_pass http://127.0.0.1:13327;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

## If it does not work

| What you see | Why |
| --- | --- |
| The browser finds no server | The name leads elsewhere, port 443 is not open, or the link starts with `http://` instead of `https://` |
| The browser warns about the certificate | It is for another name, or lacks those between it and the authority |
| "the server has no page at this address" | The address bar and `-allow-origin` differ, or the proxy changes `Host` |
| The page shows, but logging in fails at once | `server=` in the link is not `wss://`, the page's name and `/v1/play` |
| "Client sent an HTTP request to an HTTPS server" | The link has a port, but starts with `http://` instead of `https://` |
| The proxy answers 502 | `-proxy` is not the address the proxy connects from; the log says `proxy.stranger` |
| It works, but stutters now and then | UDP may be blocked, so that a lost packet holds up all that follow. Open port 443 for UDP too, in the firewall and the router |
| "another server uses this state directory" | It is running already |
| Everything is refused with 400 behind a proxy | It does not send `X-Forwarded-For`; the log says `proxy.no-address` |

`./atrinik-server config` with the same settings shows what is in force.
