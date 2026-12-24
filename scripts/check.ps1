[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet("fmt-check", "test", "race", "vet", "build", "check")]
    [string]$Target = "check"
)

$ErrorActionPreference = "Stop"
$repositoryRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path

function Invoke-Go {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Arguments)

    & go @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "go $($Arguments -join ' ') failed with exit code $LASTEXITCODE"
    }
}

function Invoke-FormatCheck {
    $unformatted = @(& gofmt -l .)
    if ($LASTEXITCODE -ne 0) {
        throw "gofmt failed with exit code $LASTEXITCODE"
    }
    if ($unformatted.Count -gt 0) {
        $unformatted | ForEach-Object { Write-Error "not gofmt-formatted: $_" }
        throw "format check failed"
    }
}

function Invoke-Target {
    param([string]$Name)

    switch ($Name) {
        "fmt-check" { Invoke-FormatCheck }
        "test" { Invoke-Go test ./... }
        "race" { Invoke-Go test -race ./... }
        "vet" { Invoke-Go vet ./... }
        "build" { Invoke-Go build ./... }
        "check" {
            Invoke-FormatCheck
            Invoke-Go test ./...
            Invoke-Go test -race ./...
            Invoke-Go vet ./...
            Invoke-Go build ./...
        }
    }
}

Push-Location -LiteralPath $repositoryRoot
try {
    Invoke-Target $Target
}
finally {
    Pop-Location
}
