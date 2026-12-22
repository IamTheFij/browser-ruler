-- Browser Ruler URL handler.
--
-- Compiled into BrowserRuler.app by macos/build-app.sh. Launch Services
-- delivers http/https links to the app as a GetURL event, which AppleScript
-- surfaces here as "open location"; the Go binary does the actual routing.

on open location theURL
	set appPath to POSIX path of (path to me)
	set binPath to appPath & "/Contents/MacOS/browser-ruler"
	do shell script quoted form of binPath & " " & quoted form of theURL
end open location
