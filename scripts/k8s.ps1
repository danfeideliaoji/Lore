[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [ValidateSet("validate", "up", "status", "certs", "down")]
    [string]$Command = "status",

    [string]$OutputDirectory
)

$ErrorActionPreference = "Stop"
$ClusterName = "task-platform-study"
$ContextName = "kind-task-platform-study"
$Namespace = "task-platform-study"
$Image = "task-platform:k8s-study"
$RepositoryRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path
$ManifestRoot = Join-Path $RepositoryRoot "deploy\kubernetes"

function Resolve-Executable {
    param([string]$Name)

    $command = Get-Command $Name -ErrorAction SilentlyContinue
    if ($command) {
        return $command.Source
    }
    if ($Name -eq "kind") {
        $packageRoot = Join-Path $env:LOCALAPPDATA "Microsoft\WinGet\Packages"
        $candidate = Get-ChildItem -LiteralPath $packageRoot -Filter "kind.exe" -Recurse -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -like "*Kubernetes.kind*" } |
            Select-Object -First 1
        if ($candidate) {
            return $candidate.FullName
        }
    }
    throw "required executable '$Name' was not found"
}

function Invoke-Checked {
    param(
        [string]$Executable,
        [string[]]$Arguments
    )

    & $Executable @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable $($Arguments -join ' ') failed with exit code $LASTEXITCODE"
    }
}

function Get-LabClusters {
    $clusters = @(& $script:KindExecutable get clusters)
    if ($LASTEXITCODE -ne 0) {
        throw "kind get clusters failed with exit code $LASTEXITCODE"
    }
    return $clusters
}

function Assert-DockerReady {
    & $script:DockerExecutable version --format "{{.Server.Version}}" *> $null
    if ($LASTEXITCODE -ne 0) {
        throw "Docker Desktop is not running"
    }
}

function Assert-LabContext {
    if ((Get-LabClusters) -notcontains $ClusterName) {
        throw "kind cluster '$ClusterName' does not exist; run scripts/k8s.ps1 up first"
    }
    $contexts = @(& $script:KubectlExecutable config get-contexts -o name)
    if ($LASTEXITCODE -ne 0 -or $contexts -notcontains $ContextName) {
        throw "Kubernetes context '$ContextName' does not exist"
    }
}

function Invoke-Kubectl {
    param(
        [string[]]$Arguments,
        [switch]$Namespaced
    )

    $scope = @("--context", $ContextName)
    if ($Namespaced) {
        $scope += @("--namespace", $Namespace)
    }
    Invoke-Checked $script:KubectlExecutable ($scope + $Arguments)
}

function Test-KubernetesObject {
    param(
        [string]$Resource,
        [string]$Name
    )

    $objects = @(& $script:KubectlExecutable --context $ContextName --namespace $Namespace get $Resource -o name)
    if ($LASTEXITCODE -ne 0) {
        throw "list Kubernetes resource '$Resource' failed"
    }
    return $objects -contains "$Resource/$Name"
}

function Apply-GeneratedYaml {
    param([string[]]$CreateArguments)

    $yaml = & $script:KubectlExecutable --context $ContextName --namespace $Namespace @CreateArguments --dry-run=client -o yaml
    if ($LASTEXITCODE -ne 0) {
        throw "kubectl create generated resource failed"
    }
    $yaml | & $script:KubectlExecutable --context $ContextName --namespace $Namespace apply -f -
    if ($LASTEXITCODE -ne 0) {
        throw "kubectl apply generated resource failed"
    }
}

function New-RandomPassword {
    $bytes = New-Object byte[] 24
    $generator = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $generator.GetBytes($bytes)
    }
    finally {
        $generator.Dispose()
    }
    return [Convert]::ToBase64String($bytes).TrimEnd("=").Replace("+", "-").Replace("/", "_")
}

function Remove-VerifiedTemporaryDirectory {
    param([string]$Path)

    if (-not (Test-Path -LiteralPath $Path)) {
        return
    }
    $resolved = (Resolve-Path -LiteralPath $Path).Path
    $temporaryRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath())
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or $resolved -eq $temporaryRoot) {
        throw "refusing to remove non-temporary directory '$resolved'"
    }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}

function Ensure-GeneratedResources {
    Apply-GeneratedYaml @("create", "configmap", "task-platform-migrations", "--from-file=$($RepositoryRoot)\migrations")

    $needRuntime = -not (Test-KubernetesObject "secret" "task-platform-runtime")
    $needCertificates = -not (Test-KubernetesObject "secret" "task-platform-mtls")
    if (-not $needRuntime -and -not $needCertificates) {
        return
    }

    $temporaryDirectory = Join-Path ([System.IO.Path]::GetTempPath()) ("task-platform-k8s-" + [Guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $temporaryDirectory | Out-Null
    try {
        if ($needRuntime) {
            $password = New-RandomPassword
            $dsn = "root:$password@tcp(mysql:3306)/task_platform?parseTime=true&loc=UTC"
            Apply-GeneratedYaml @(
                "create", "secret", "generic", "task-platform-runtime",
                "--from-literal=mysql-root-password=$password",
                "--from-literal=coordinator-mysql-dsn=$dsn",
                "--from-literal=fulfillment-mysql-dsn=$dsn"
            )
        }
        if ($needCertificates) {
            $certificateDirectory = Join-Path $temporaryDirectory "certs"
            Push-Location -LiteralPath $RepositoryRoot
            try {
                Invoke-Checked $script:GoExecutable @("run", "./cmd/devcert", "-dir", $certificateDirectory)
            }
            finally {
                Pop-Location
            }
            Apply-GeneratedYaml @(
                "create", "secret", "generic", "task-platform-mtls",
                "--from-file=ca.crt=$certificateDirectory\ca.crt",
                "--from-file=ca.key=$certificateDirectory\ca.key",
                "--from-file=server.crt=$certificateDirectory\server.crt",
                "--from-file=server.key=$certificateDirectory\server.key",
                "--from-file=worker.crt=$certificateDirectory\worker.crt",
                "--from-file=worker.key=$certificateDirectory\worker.key"
            )
        }
    }
    finally {
        Remove-VerifiedTemporaryDirectory $temporaryDirectory
    }
}

function Invoke-Validate {
    Assert-DockerReady
    $manifestText = Get-ChildItem -LiteralPath $ManifestRoot -Filter "*.yaml" | Get-Content -Raw
    if ($manifestText -match "(?m)^kind:\s+Secret\s*$") {
        throw "committed Kubernetes manifests must not contain Secrets"
    }
    if ($manifestText -match "(?m)^\s*privileged:\s*true\s*$") {
        throw "privileged Kubernetes containers are forbidden"
    }
    if ($manifestText -match "(?m)^\s*image:\s*\S+:latest\s*$") {
        throw "unbounded latest image tags are forbidden"
    }
    $coordinatorManifest = Get-Content -Raw -LiteralPath (Join-Path $ManifestRoot "50-coordinator.yaml")
    if ($coordinatorManifest -notmatch "(?m)^\s*replicas:\s*1\s*$") {
        throw "Coordinator must have exactly one replica"
    }
    if ((Get-LabClusters) -contains $ClusterName) {
        Assert-LabContext
        Invoke-Kubectl @("apply", "--dry-run=server", "-f", $ManifestRoot)
    }
    else {
        Write-Host "Static validation passed; server validation will run during 'up'."
    }
}

function Invoke-Up {
    Assert-DockerReady
    if ((Get-LabClusters) -notcontains $ClusterName) {
        Invoke-Checked $script:KindExecutable @("create", "cluster", "--name", $ClusterName, "--wait", "120s")
    }
    Assert-LabContext

    Push-Location -LiteralPath $RepositoryRoot
    try {
        Invoke-Checked $script:DockerExecutable @("build", "--tag", $Image, ".")
        Invoke-Checked $script:KindExecutable @("load", "docker-image", $Image, "--name", $ClusterName)
    }
    finally {
        Pop-Location
    }

    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "00-namespace.yaml"))
    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "10-config.yaml")) -Namespaced
    Ensure-GeneratedResources
    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "20-mysql.yaml")) -Namespaced
    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "30-redis.yaml")) -Namespaced
    Invoke-Kubectl @("wait", "--for=condition=Ready", "pod", "-l", "app.kubernetes.io/name=mysql", "--timeout=180s") -Namespaced
    Invoke-Kubectl @("rollout", "status", "deployment/redis", "--timeout=180s") -Namespaced

    Invoke-Kubectl @("delete", "job", "task-platform-migration", "--ignore-not-found=true", "--wait=true") -Namespaced
    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "40-migration.yaml")) -Namespaced
    Invoke-Kubectl @("wait", "--for=condition=complete", "job/task-platform-migration", "--timeout=300s") -Namespaced

    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "50-coordinator.yaml")) -Namespaced
    Invoke-Kubectl @("rollout", "status", "deployment/coordinator", "--timeout=180s") -Namespaced
    Invoke-Kubectl @("apply", "-f", (Join-Path $ManifestRoot "60-worker.yaml")) -Namespaced
    Invoke-Kubectl @("rollout", "status", "deployment/worker", "--timeout=180s") -Namespaced
    Invoke-Status
}

function Invoke-Status {
    Assert-LabContext
    Invoke-Kubectl @("get", "pods,jobs,services,deployments,statefulsets", "-o", "wide") -Namespaced
    Invoke-Kubectl @("get", "events", "--sort-by=.metadata.creationTimestamp", "--field-selector", "type!=Normal") -Namespaced
}

function Invoke-CertificateExport {
    if ([string]::IsNullOrWhiteSpace($OutputDirectory)) {
        throw "certs requires -OutputDirectory"
    }
    Assert-LabContext
    $target = [System.IO.Path]::GetFullPath($OutputDirectory)
    New-Item -ItemType Directory -Force -Path $target | Out-Null
    $json = & $script:KubectlExecutable --context $ContextName --namespace $Namespace get secret task-platform-mtls -o json
    if ($LASTEXITCODE -ne 0) {
        throw "read task-platform-mtls Secret failed"
    }
    $secret = $json | ConvertFrom-Json
    foreach ($name in @("ca.crt", "worker.crt", "worker.key")) {
        $encoded = $secret.data.$name
        if ([string]::IsNullOrWhiteSpace($encoded)) {
            throw "Secret is missing $name"
        }
        [System.IO.File]::WriteAllBytes((Join-Path $target $name), [Convert]::FromBase64String($encoded))
    }
    Write-Host "Exported client certificates to $target"
}

function Invoke-Down {
    $clusters = Get-LabClusters
    if ($clusters -notcontains $ClusterName) {
        Write-Host "kind cluster '$ClusterName' is already absent"
        return
    }
    Assert-LabContext
    $nodeName = "$ClusterName-control-plane"
    $mountJson = & $script:DockerExecutable inspect $nodeName --format "{{json .Mounts}}"
    if ($LASTEXITCODE -ne 0) {
        throw "inspect exact kind node '$nodeName' failed"
    }
    $mounts = ConvertFrom-Json -InputObject ($mountJson -join "")
    $labVolumes = @($mounts | Where-Object {
        $_.Type -eq "volume" -and $_.Destination -eq "/var" -and $_.Name -match "^[a-f0-9]{64}$"
    } | ForEach-Object { $_.Name })
    Invoke-Checked $script:KindExecutable @("delete", "cluster", "--name", $ClusterName)
    $existingVolumes = @(& $script:DockerExecutable volume ls --quiet)
    if ($LASTEXITCODE -ne 0) {
        throw "list Docker volumes failed"
    }
    foreach ($volume in $labVolumes) {
        if ($existingVolumes -contains $volume) {
            Invoke-Checked $script:DockerExecutable @("volume", "rm", $volume)
        }
    }
}

$script:GoExecutable = Resolve-Executable "go"
$script:DockerExecutable = Resolve-Executable "docker"
$script:KubectlExecutable = Resolve-Executable "kubectl"
$script:KindExecutable = Resolve-Executable "kind"

Push-Location -LiteralPath $RepositoryRoot
try {
    switch ($Command) {
        "validate" { Invoke-Validate }
        "up" { Invoke-Up }
        "status" { Invoke-Status }
        "certs" { Invoke-CertificateExport }
        "down" { Invoke-Down }
    }
}
finally {
    Pop-Location
}
