# PocketSmith at a Glance

A single-page dashboard for your home network. It shows account balances and how they
have changed, estimates credit card statements, and tells you whether your expenses
account can cover what is coming up. It only ever reads from PocketSmith.

How it works is described in [SPEC.md](SPEC.md).

## Run it

You need Go and a PocketSmith developer key.

```bash
mkdir -p secrets && chmod 700 secrets
```

Save your key as `secrets/pocketsmith_key`, then:

```bash
cp config.example.yaml config.yaml
```

```bash
go build -o psdash ./cmd/psdash && ./psdash
```

Open <http://127.0.0.1:8080>. Every setting is explained in `config.example.yaml`. The
config is read once at startup, so restart after changing it. Rebuild before using a
setting from a newer version, because unknown settings stop the app from starting.

`./psdash -statements` prints each card's estimate next to what you actually paid.

## Put it on a server

These steps are for a Linux server that uses systemd.

**There is no login.** Anyone who can reach the address can see your balances. Keep it on
your home network: no port forwarding, no public DNS record, no reverse proxy.

**1. Build it**, using `arm64` instead of `amd64` for a Raspberry Pi or other ARM machine:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o psdash-linux ./cmd/psdash
```

**2. Prepare the server.** On the server:

```bash
sudo useradd --system --home /opt/psdash --shell /usr/sbin/nologin psdash
```

```bash
sudo mkdir -p /opt/psdash/data /opt/psdash/secrets /opt/psdash/backups
```

```bash
sudo apt install sqlite3 ca-certificates tzdata
```

**3. Copy the files.** Stop the app on your computer first, so the database is complete.
Copying the database keeps your balance history, goals and typed statement amounts, which
PocketSmith cannot give back. On your computer, with your server's name in place of
`YOUR-SERVER`:

```bash
ssh YOUR-SERVER mkdir -p -m 700 psdash-setup && scp -r psdash-linux config.yaml secrets/pocketsmith_key data/psdash.db deploy YOUR-SERVER:psdash-setup/
```

Then on the server:

```bash
cd ~/psdash-setup && sudo cp psdash-linux /opt/psdash/psdash && sudo cp config.yaml deploy/backup.sh /opt/psdash/ && sudo cp pocketsmith_key /opt/psdash/secrets/ && sudo cp psdash.db /opt/psdash/data/ && sudo cp deploy/*.service deploy/*.timer /etc/systemd/system/
```

```bash
sudo chown -R psdash:psdash /opt/psdash && sudo chmod -R go= /opt/psdash && sudo chmod u+x /opt/psdash/psdash /opt/psdash/backup.sh
```

Once everything works, delete `~/psdash-setup`, because it holds a copy of your key.

**4. Set the address.** In `/opt/psdash/config.yaml`, set `listen` to the server's own
address on your network, such as `192.168.1.10:8080`. Reserve that address for the server
in your router, because the app cannot start if it changes.

**5. Start it, now and on every boot:**

```bash
sudo systemctl daemon-reload && sudo systemctl enable --now psdash.service psdash-backup.timer
```

Check it with `systemctl status psdash`, and read its log with `journalctl -u psdash -f`.

Run only one copy. Leave the one on your computer stopped once the server is running, or
the two will record separate histories.

## Backups

The timer backs up the database every day to `/opt/psdash/backups` and keeps 30 days. Run
one straight away to check that it works:

```bash
sudo systemctl start psdash-backup.service && sudo ls -l /opt/psdash/backups
```

These are on the same disk as the original, so copy them to another machine too.

To restore one, stop the app, replace the database, and start it again:

```bash
sudo systemctl stop psdash && sudo rm -f /opt/psdash/data/psdash.db-wal /opt/psdash/data/psdash.db-shm
```

```bash
sudo -u psdash cp /opt/psdash/backups/psdash-YYYY-MM-DD.db /opt/psdash/data/psdash.db && sudo systemctl start psdash
```

Do not keep the running database in a synced folder such as Dropbox. Syncing it while it
is being written can corrupt it.

## Update

Build as in step 1, then on your computer:

```bash
scp psdash-linux YOUR-SERVER:
```

On the server, back up first, because a new version may change the database:

```bash
sudo systemctl start psdash-backup.service && sudo install -o psdash -g psdash -m 700 ~/psdash-linux /opt/psdash/psdash && sudo systemctl restart psdash
```
