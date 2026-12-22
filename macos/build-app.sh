#!/bin/sh
#
# Builds a BrowserRuler.app bundle around a compiled Go binary.
#
# The bundle's executable is an AppleScript applet (compiled with
# osacompile) that receives GetURL events from Launch Services and forwards
# the URL to the Go binary, which does the browser routing.
#
# Usage: macos/build-app.sh <path-to-go-binary> <dest.app>
#
# Requires osacompile, PlistBuddy, sips and iconutil, all part of macOS itself.

set -eu

if [ $# -ne 2 ]; then
    echo "usage: build-app.sh <path-to-go-binary> <dest.app>" >&2
    exit 2
fi

BIN_PATH=$1
APP_PATH=$2
SCRIPT_DIR=$(cd -- "$(dirname -- "$0")" && pwd)
PLIST="$APP_PATH/Contents/Info.plist"
PB=/usr/libexec/PlistBuddy
ICON_SRC="$SCRIPT_DIR/icons/switchboard-1024.png"

rm -rf "$APP_PATH"
osacompile -o "$APP_PATH" "$SCRIPT_DIR/url-handler.applescript"
cp "$BIN_PATH" "$APP_PATH/Contents/MacOS/browser-ruler"

# Build the app icon: resize the 1024px source into a full iconset with
# sips, then pack it into an .icns with iconutil.
if [ -f "$ICON_SRC" ]; then
	ICONSET=$(mktemp -d)/Switchboard.iconset
	mkdir -p "$ICONSET" "$APP_PATH/Contents/Resources"
	for size in 16 32 128 256 512; do
		sips -z "$size" "$size" "$ICON_SRC" --out "$ICONSET/icon_${size}x${size}.png" >/dev/null
		sips -z "$((size * 2))" "$((size * 2))" "$ICON_SRC" --out "$ICONSET/icon_${size}x${size}@2x.png" >/dev/null
	done
	iconutil -c icns "$ICONSET" -o "$APP_PATH/Contents/Resources/Switchboard.icns"
	rm -rf "$(dirname "$ICONSET")"
fi

# The applet runner's name can vary, so keep whatever osacompile chose.
EXEC_NAME=$("$PB" -c "Print :CFBundleExecutable" "$PLIST")

# Write a complete Info.plist. Following Finicky's plist: the default browser
# picker appears to want http/https URL schemes plus HTML document types and
# the web browsing activity type, not just the schemes alone.
cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>Browser Ruler</string>
	<key>CFBundleExecutable</key>
	<string>$EXEC_NAME</string>
	<key>CFBundleIconFile</key>
	<string>Switchboard.icns</string>
	<key>CFBundleIdentifier</key>
	<string>com.iamthefij.browser-ruler</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>Browser Ruler</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>1.0</string>
	<key>CFBundleVersion</key>
	<string>1</string>
	<key>LSUIElement</key>
	<true/>
	<key>LSMinimumSystemVersion</key>
	<string>10.13</string>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleTypeRole</key>
			<string>Viewer</string>
			<key>CFBundleURLName</key>
			<string>Browser Ruler URL Handler</string>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>http</string>
				<string>https</string>
			</array>
		</dict>
	</array>
	<key>CFBundleDocumentTypes</key>
	<array>
		<dict>
			<key>CFBundleTypeName</key>
			<string>HTML Document</string>
			<key>CFBundleTypeRole</key>
			<string>Viewer</string>
			<key>LSItemContentTypes</key>
			<array>
				<string>public.html</string>
			</array>
		</dict>
		<dict>
			<key>CFBundleTypeName</key>
			<string>XHTML Document</string>
			<key>CFBundleTypeRole</key>
			<string>Viewer</string>
			<key>LSItemContentTypes</key>
			<array>
				<string>public.xhtml</string>
			</array>
		</dict>
	</array>
	<key>NSUserActivityTypes</key>
	<array>
		<string>NSUserActivityTypeBrowsingWeb</string>
	</array>
</dict>
</plist>
EOF
