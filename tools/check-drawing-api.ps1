#requires -Version 7.0

$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

Push-Location (Join-Path $PSScriptRoot '../work')
try {
    go test -count=1 -timeout 90s -run '^(TestAPIDrawing|TestMCPDrawing|TestDrawingAPISettingsInstructions|TestMCPChangesAScript|TestMCPSettingsPage|TestLocalAPIEndToEnd|TestEnglishShowsNoChinese)' .
    if ($LASTEXITCODE -ne 0) {
        throw 'Drawing API regression tests failed.'
    }
    go test -count=1 ./lang
    if ($LASTEXITCODE -ne 0) {
        throw 'Translation tests failed.'
    }
}
finally {
    Pop-Location
}
