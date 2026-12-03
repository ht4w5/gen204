# Install

1. Build the CGO-free static binary (from the repo root):

       make build

   This writes ./build/gen204.

2. Install the binary:

       install -m 0755 build/gen204 /usr/local/bin/gen204

3. Create the dedicated system user (no home, no login shell):

       useradd --system --user-group --no-create-home \
               --shell /usr/sbin/nologin gen204

4. Install the unit:

       install -m 0644 configs/gen204.service /etc/systemd/system/gen204.service

5. Enable and start:

       systemctl daemon-reload
       systemctl enable --now gen204.service

   Inspect with `systemctl status gen204.service`.

# Uninstall

`systemctl disable --now gen204.service`, then remove the unit file and
`/usr/local/bin/gen204`, and `userdel gen204` if no longer wanted.
