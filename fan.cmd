@echo off
rem Wrapper for the fan-gui command line.
rem fan-gui.exe is a GUI-subsystem exe, so PowerShell does not wait for it and
rem its output can land after the prompt. Running it through this .cmd makes
rem the shell wait for the result, e.g.:  .\fan.cmd status
"%~dp0fan-gui.exe" %*
exit /b %ERRORLEVEL%
