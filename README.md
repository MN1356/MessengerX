# MessengerX

Native Facebook Messenger client for BlackBerry 10 (Cascades / Qt 4.8) with an embedded Go daemon running on QNX ARMv7.

**[Website](https://mn1356.github.io/MessengerX/)** · **[GitHub Releases](https://github.com/MN1356/MessengerX/releases/latest)** · **[BAR Installer](https://barinstaller.online/download/Messengers/MessengerX-release.bar)**

## Install

Requires BlackBerry 10 OS **10.3.1+**.

1. **BAR Installer (easiest):** Open BAR Installer on your phone and install **MessengerX**.
2. **Manual sideload:** Download `MessengerX-release.bar` from [GitHub Releases](https://github.com/MN1356/MessengerX/releases/latest) and install it using **Sachesi**, **Darcy's BB Tools**, or `blackberry-deploy`.

On first launch, sign in with your Facebook account (or import browser cookies). If you want encrypted (E2EE) message history restored, enter your 6-digit Messenger PIN.

## What Works

- **Chats & E2EE:** standard and encrypted conversations, replies, emoji reactions, message bump, unsend, typing indicators, `@mentions`, link previews, polls, forwarding, 12-color chat themes, and Unicode 14–16 emojis.
- **Media:** photos, videos, inline MP4-GIF playback, voice notes, files up to 25 MB, camera capture, and GPS location sharing.
- **Voice & Video Calls:** incoming and outgoing E2EE calls (Opus + SpeexDSP audio, H.264 video with camera switch and swappable PiP), proximity sensor blackout, ringtone/vibration synced with BB10 notifications, and lock-screen Hub call routing.
- **BlackBerry 10 Integration:** left-edge swipe tabs (`Chats`, `People & Stories`, `Archived Chats`, `Calls`), BlackBerry Hub notifications, Headless background service, Active Frame, system Share target, 6-digit App Lock PIN, Dark / Light / Compact modes, and 12 UI languages.

**Current limitations:**
- The **Stories** tab is currently a placeholder (still in development).
- Live **Active Status** (who is online right now) is not yet populated automatically.

## How It Works

The app has three parts inside one `.bar` package:
- `Messenger10` — C++/QML Cascades UI.
- `Messenger10Headless` — background service for Hub notifications and incoming calls.
- `messenger-daemon` — bundled Go QNX ARMv7 daemon (`messagix` + `whatsmeow` + `pion/webrtc`) that talks to Meta over TLS 1.2 and exposes a local API on `127.0.0.1` to the UI and headless service.

## Build & Deploy

```bash
# Full build: Go unit tests + QNX ARMv7 daemon + UI/Headless + dev & release BARs
./build.sh --backend

# UI / C++ only (reuses existing Go daemon binary)
./build.sh

# Deploy dev BAR to a BB10 device over Wi-Fi (or USB: 169.254.0.1)
BB10_PASSWORD='<dev_password>' ./deploy.sh 192.168.0.100
```

Outputs:
- `build/MessengerX-dev.bar` — development build for device testing
- `build/MessengerX-release.bar` — release build

Directory layout:
```text
assets/        Cascades QML screens, icons, emoji PNGs & font
src/           C++ UI backend, Hub UDS, voice, audio & video bridges
headless/      Headless background service
backend/       Go QNX ARMv7 Messenger / E2EE / WebRTC daemon
third_party/   Patched mautrix-meta dependency
res_hub/       Hub icons and call ringtone/ringback WAVs
lib/           Bundled QNX ARM shared libraries (libq10dsp, libq10video)
```

## Credits

- [mautrix-meta](https://github.com/mautrix/meta) (**AGPL-3.0-or-later**) — Meta Lightspeed (`messagix`) protocol and encrypted backup recovery.
- [whatsmeow](https://github.com/tulir/whatsmeow) (**MPL-2.0**) — E2EE Armadillo / WhatsApp transport and Signal store.
- [XIAZY/go-qnx](https://github.com/XIAZY/go-qnx) (**BSD-3-Clause**) — Go toolchain port for QNX 6.6 / BlackBerry 10 ARMv7.
- [Pion WebRTC](https://github.com/pion/webrtc) (**MIT**) — Pure-Go WebRTC ICE/DTLS/SRTP media transport.
- [Opus](https://github.com/xiph/opus) & [SpeexDSP](https://github.com/xiph/speexdsp) (**BSD-3-Clause**) — VoIP audio codec, echo cancellation, and noise suppression.
- [FFmpeg](https://ffmpeg.org) (`libq10video.so`, **LGPL-2.1-or-later**) — H.264 software video decoding.
- [BBerryLife/zalo10](https://github.com/BBerryLife/zalo10) (**GPL-3.0**) & the BB10 community — Cascades UI, Hub/Headless integration, and Q10 VoIP/H.264 reference.

## License

Licensed under **AGPL-3.0-or-later** (see [LICENSE](LICENSE)) due to integration with `mautrix-meta`. Third-party libraries retain their own licenses listed above.

Independent open-source project for BlackBerry 10 — not affiliated with Meta Platforms, Inc.
