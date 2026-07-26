# Third-party notices

OpenHuntkey vendors the following Go packages for reproducible offline builds:

- `github.com/lxn/walk` — BSD-style license
- `github.com/lxn/win` — BSD-style license
- `golang.org/x/sys` — BSD-style license
- `gopkg.in/Knetic/govaluate.v3` — MIT license

Their complete license texts are retained in the corresponding `vendor/` directories.

The embedded `adb.exe`, `AdbWinApi.dll`, and `AdbWinUsbApi.dll` are the Android Debug Bridge runtime copied from the device vendor bundle supplied in this repository. Redistribution outside the device/software license supplied by that vendor should be reviewed separately.
