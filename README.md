# MessengerX

**[Official Site & Download](https://mn1356.github.io/MessengerX/)** · **[Latest Release (.bar)](https://github.com/MN1356/MessengerX/releases/latest)**

Native BlackBerry 10 (Cascades / Qt 4.8) client for Facebook Messenger, powered by an embedded Go (`messagix` + `whatsmeow`) daemon running natively on QNX ARMv7.

## Features
- **Native Cascades UI**: tuned for square (Q10 / Classic / Passport) and 16:9 BB10 screens with AMOLED Dark Mode, Light Mode, Compact Mode, and 12 UI languages.
- **Standard & E2EE chats**: text messages, replies, emoji reactions, link previews, unsend, typing indicators, online status, and 6-digit PIN encrypted history restore.
- **Rich media**: photos, videos, audio, files up to 25 MB, Camera capture, voice notes, and GPS location sharing.
- **Voice & Video calls**: incoming & outgoing E2EE calls with Opus/SpeexDSP audio, bidirectional H.264 video, mid-call camera toggle/switch, and swappable PiP preview.
- **BlackBerry 10 integration**: BlackBerry Hub notifications, Headless background service (with optional 128 MB memory patch), Active Frame, and system Share target.

## Project Structure
```text
MessengerX/
├── assets/              # Cascades QML screens and icons
├── src/                 # C++ Cascades UI, Hub UDS, voice, audio & video bridges
├── headless/            # Background service entry point
├── res_hub/             # 81x81 BlackBerry Hub icons
├── lib/                 # Bundled QNX ARM shared libraries
├── backend/             # Go QNX ARMv7 Messenger/E2EE daemon
├── third_party/         # Patched mautrix-meta dependency
├── bar-descriptor.xml   # BB10 package descriptor
├── messenger10.pro      # QMake project file
└── deploy.sh            # Deploy BAR to a BB10 device
```

## Build & Deploy
```bash
# Build Go QNX ARM daemon + package dev & release BARs
./build.sh --backend

# Package UI-only changes
./build.sh

# Outputs:
#   build/MessengerX-dev.bar      (development testing)
#   build/MessengerX-release.bar  (release distribution)

# Deploy dev build to a BB10 device
./deploy.sh 192.168.0.100 build/MessengerX-dev.bar
```

## Credits & References
- [mautrix-meta](https://github.com/mautrix/meta) (**AGPL-3.0-or-later**) — Meta Lightspeed/MQTT (`messagix`) protocol and Labyrinth/Vesta encrypted backup recovery.
- [whatsmeow](https://github.com/tulir/whatsmeow) (**MPL-2.0**) — E2EE Armadillo / WhatsApp transport and Signal session store.
- [XIAZY/go-qnx](https://github.com/XIAZY/go-qnx) (**BSD-3-Clause**) — Go compiler and runtime port for QNX 6.6 / BlackBerry 10 ARMv7.
- [Pion WebRTC](https://github.com/pion/webrtc) (**MIT**) — Pure-Go WebRTC ICE/DTLS/SRTP media transport.
- [Opus](https://github.com/xiph/opus) & [SpeexDSP](https://github.com/xiph/speexdsp) (**BSD-3-Clause**) — VoIP audio codec, acoustic echo cancellation, and noise suppression.
- [FFmpeg](https://ffmpeg.org) (`libq10video.so`, **LGPL-2.1-or-later**) — H.264 software video decoding.
- [BBerryLife/zalo10](https://github.com/BBerryLife/zalo10) (**GPL-3.0**) & BB10 community — BlackBerry 10 Cascades UI, Hub/Headless integration, and Q10 VoIP/H.264 media reference.

## License
**MessengerX** is licensed under the **GNU Affero General Public License v3.0 or later (AGPL-3.0-or-later)** — see [LICENSE](LICENSE) — as required by its direct integration with `mautrix-meta` (`AGPL-3.0-or-later`). Third-party libraries retain their respective licenses listed above.

Independent open-source community project for BlackBerry 10 — not affiliated with Meta Platforms, Inc.
