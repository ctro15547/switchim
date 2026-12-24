#!/bin/sh
# Build dist/SwitchIM.app — the menu bar app wrapping the switchd daemon.
set -e
cd "$(dirname "$0")"

APP=dist/SwitchIM.app
VERSION=$(grep '^const version' cmd/switchd/main.go | awk '{print $4}' | tr -d '"')

rm -rf dist
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

echo "building switchim $VERSION..."
go build -trimpath -ldflags "-s -w" -o "$APP/Contents/MacOS/switchim" ./cmd/switchim

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>SwitchIM</string>
	<key>CFBundleDisplayName</key>
	<string>SwitchIM</string>
	<key>CFBundleIdentifier</key>
	<string>com.switchim.app</string>
	<key>CFBundleVersion</key>
	<string>$VERSION</string>
	<key>CFBundleShortVersionString</key>
	<string>$VERSION</string>
	<key>CFBundleExecutable</key>
	<string>switchim</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>LSMinimumSystemVersion</key>
	<string>12.0</string>
	<key>LSUIElement</key>
	<true/>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
PLIST

codesign --force --sign - "$APP" 2>/dev/null
echo "Built $APP (version $VERSION)"
echo "Install: drag SwitchIM.app to /Applications, then double-click."
