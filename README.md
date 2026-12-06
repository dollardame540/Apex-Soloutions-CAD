# Apex CAD — Native Windows 0.2

A native Windows desktop CAD evaluation application for police, fire, EMS, company police, campus police, private security and enterprise operations. The application uses Win32 controls and the Windows SQLite library. No browser or HTTP server is required.

## Build and run

On Windows 10/11 x64, install Go 1.23.2 or newer, clone this repository and run:

```powershell
go test -count=1 -v ./...
go build -ldflags "-H=windowsgui" -o ApexCAD_Native.exe .
.\ApexCAD_Native.exe
```

The built executable requires neither Go nor a web runtime on the target computer. It uses the standard Windows winsqlite3.dll. The executable is unsigned.

Create the first administrator with a password of at least 12 characters, configure your agency, then configure call natures, units, businesses, contacts, commands and other codes. Create a fictional call, assign an available unit, update status, clear the assignment and close the call with a disposition. Open incident and unit boards in separate native windows.

The database is created in the current Windows user's configuration directory under ApexCAD-Native/apex.db. Do not commit the database or use it with real operational records.

## Status and limitations

Local single-workstation evaluation software only. Direct service integration tests passed on Linux and the Windows GUI executable cross-compiled successfully. The graphical Windows runtime has not been validated. No CJIS certification. Response plans, notifications and views are stored configuration only. Live GIS, radio, licensed emergency dispatch integration, advanced form designer and networked deployment remain unfinished.

No third-party CAD binaries, operational data, credentials or proprietary manuals are included.
