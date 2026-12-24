[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet("generate", "check")]
    [string]$Target = "generate"
)

$ErrorActionPreference = "Stop"
$repositoryRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path
$image = "bufbuild/buf@sha256:0ba85232090eb7c83e718b791fc5cb9e0c6756b37f121ec858fb0407a168c269"
$generatedFiles = @(
    "api/taskplatform/v1/task_service.pb.go",
    "api/taskplatform/v1/task_service_grpc.pb.go"
)

function Get-ContentHash([string]$path) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        return $null
    }
    return (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
}

Push-Location -LiteralPath $repositoryRoot
try {
    $before = @{}
    if ($Target -eq "check") {
        foreach ($file in $generatedFiles) {
            $before[$file] = Get-ContentHash $file
        }
    }

    & docker run --rm -v "${repositoryRoot}:/workspace" -w /workspace $image generate
    if ($LASTEXITCODE -ne 0) {
        throw "Buf generation failed with exit code $LASTEXITCODE"
    }

    if ($Target -eq "check") {
        $stale = @()
        foreach ($file in $generatedFiles) {
            if ($before[$file] -ne (Get-ContentHash $file)) {
                $stale += $file
            }
        }
        if ($stale.Count -gt 0) {
            $stale | ForEach-Object { Write-Error "generated protobuf file is stale: $_" }
            throw "generated protobuf files are stale"
        }
    }
}
finally {
    Pop-Location
}
