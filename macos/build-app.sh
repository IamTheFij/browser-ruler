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
# Requires osacompile and PlistBuddy, both part of macOS itself.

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

rm -rf "$APP_PATH"
osacompile -o "$APP_PATH" "$SCRIPT_DIR/url-handler.applescript"
cp "$BIN_PATH" "$APP_PATH/Contents/MacOS/browser-ruler"

# Give the bundle a stable identity and keep it out of the Dock.
set_or_add() {
    "$PB" -c "Set $1 $2" "$PLIST" 2>/dev/null || "$PB" -c "Add $1 $2" "$PLIST"
}
set_or_add ":CFBundleIdentifier" "string com.iamthefij.browser-ruler"
set_or_add ":CFBundleName" "string Browser Ruler"
set_or_add ":LSUIElement" "bool true"

# Declare the http/https URL schemes so Launch Services routes web links here.
"$PB" -c "Add :CFBundleURLTypes array" "$PLIST"
"$PB" -c "Add :CFBundleURLTypes:0 dict" "$PLIST"
"$PB" -c "Add :CFBundleURLTypes:0:CFBundleURLName string Browser Ruler URL Handler" "$PLIST"
"$PB" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes array" "$PLIST"
"$PB" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes:0 string http" "$PLIST"
"$PB" -c "Add :CFBundleURLTypes:0:CFBundleURLSchemes:1 string https" "$PLIST"