# EasyZT for Windows (x86_64)

## Portable ZIP Usage

1. Extract `easyzt-windows-x86_64-portable.zip` to a folder (e.g. `C:\Program Files\EasyZT\`).
   Ensure the following files are in the same directory:
   - `easyzt-desktop.exe` (Tauri v2 GUI)
   - `easyzt-cli.exe` (ZeroTier-style CLI)
   - `easytier-core.exe` (EasyTier engine)
   - `wintun.dll` (Wintun virtual adapter driver)
2. Right-click `easyzt-desktop.exe` and select **Run as administrator** (or click **以管理员身份重启** inside the app banner).
3. Enter your Controller URL (e.g. `http://your-server:8080`) or import `easyzt-profile.json`.
4. Enter your **16-hex Network ID** and click **加入网络 Join**.
5. Approve the new Windows Node ID on your Web Console — EasyZT will automatically assign an IP and create the Wintun interface without flashing any console window.

## CLI Usage (PowerShell / CMD as Administrator)

```powershell
.\easyzt-cli.exe set-controller http://your-server:8080
.\easyzt-cli.exe join <16-hex-network-id>
.\easyzt-cli.exe daemon --interval 10
```

## Notes

- Closing the desktop window minimizes **EasyZT** to the system tray so active tunnels stay online. Right-click the tray icon and choose **Quit** to exit completely.
- Client identity and configuration are stored in `%APPDATA%\easyzt\`.
- Requires Microsoft Edge WebView2 Runtime (built into Windows 11 and automatically bootstrapped on Windows 10).
