# Build the GUI binary.
# -H windowsgui is required: without it Go builds a console-subsystem exe and
# Windows opens a cmd window behind the UI (log output would land there).
go build -ldflags "-H windowsgui" -o fan-gui.exe .
