# Spudshell for Android

A status-and-power remote for your fleet: see what's online, what's wrong and
how hot it is; wake devices with Wake-on-LAN and shut them down. It is a
client, not a server: it talks to any agent over Tailscale and keeps only a
small local history.

## Build

Open this folder (`android/`) in Android Studio and run the `app`
configuration, or from a shell:

```bash
./gradlew assembleDebug   # app/build/outputs/apk/debug/app-debug.apk
```

Needs JDK 17+ and the Android SDK (compileSdk 37). minSdk is 30 (Android 11).

## Pair a phone

1. Install Tailscale on the phone and sign in to your tailnet.
2. On any device's dashboard, open **Add device** and create a pairing code.
3. In the app, enter that device's address (for example
   `catalan.<tailnet>.ts.net`; port 7443 is assumed), the code, and your
   password and authenticator code.

The phone stays signed in for 90 days, then asks for the password and code
again (no new pairing code). The app asks for fingerprint, face or the screen
lock each time it opens. Remove a lost phone in the dashboard under
**Fleet settings → Phones**; that signs it out on every device within a
second or two.

## How it works

- **Identity:** an ECDSA P-256 key generated in the Android Keystore. It never
  leaves the phone's secure hardware. Agents know the phone by the SHA-256 of
  its public key and accept it over mutual TLS.
- **Pairing:** the same pairing codes as computers. The phone proves it knows
  the code with an HMAC bound to both keys (`internal/fleet/clients.go`), and
  the owner's password and TOTP code are checked before the code is used up.
- **Not a peer:** the phone receives no fleet state: no password hash, no TOTP
  secret, no alert settings.
- **Failover:** requests go to the agent that answered last, then to the
  others.
- **Background:** WorkManager checks about every 15 minutes (Android's
  minimum). It refreshes the widget and tiles, and notifies you when a device
  goes offline or gains alerts. There is no push, since there is no server.
- **Storage:** settings, the last fleet snapshot, and up to 300 history
  entries in SQLite. Logs are fetched on demand and never stored.

## Features

- Device list with status, CPU, memory, disk, hottest temperature and
  problems; Wake / Shut down buttons; Reboot and View in the ⋮ menu.
- Details sheet: firing alerts, and recent warnings and errors fetched from
  the device.
- Home-screen widget (status, alerts, temperature).
- Three Quick Settings tiles, each bound to a device in Settings: tap wakes an
  off device, or shuts down an on one after a confirmation.
- Tailscale banner with Open or Install when no VPN is up.
