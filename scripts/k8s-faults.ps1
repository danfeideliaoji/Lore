[CmdletBinding()]
param(
    [Parameter(Position = 0, Mandatory = $true)]
    [ValidateSet("worker", "coordinator", "redis", "fencing", "graceful", "acceptance")]
    [string]$Experiment
)

$ErrorActionPreference = "Stop"
$ClusterName = "task-platform-study"
$ContextName = "kind-task-platform-study"
$Namespace = "task-platform-study"
$RepositoryRoot = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot "..")).Path
$script:TemporaryDirectory = $null
$script:TaskctlExecutable = $null
$script:CertificateDirectory = $null
$script:PortForward = $null
$script:LocalPort = 0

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
    param([string]$Executable, [string[]]$Arguments)

    & $Executable @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable $($Arguments -join ' ') failed with exit code $LASTEXITCODE"
    }
}

function Invoke-Kubectl {
    param([string[]]$Arguments)

    Invoke-Checked $script:KubectlExecutable (@("--context", $ContextName, "--namespace", $Namespace) + $Arguments)
}

function Invoke-KubectlCapture {
    param([string[]]$Arguments)

    $output = @(& $script:KubectlExecutable --context $ContextName --namespace $Namespace @Arguments)
    if ($LASTEXITCODE -ne 0) {
        throw "kubectl $($Arguments -join ' ') failed with exit code $LASTEXITCODE"
    }
    return $output
}

function Assert-LabScope {
    $clusters = @(& $script:KindExecutable get clusters)
    if ($LASTEXITCODE -ne 0 -or $clusters -notcontains $ClusterName) {
        throw "kind cluster '$ClusterName' does not exist"
    }
    $contexts = @(& $script:KubectlExecutable config get-contexts -o name)
    if ($LASTEXITCODE -ne 0 -or $contexts -notcontains $ContextName) {
        throw "Kubernetes context '$ContextName' does not exist"
    }
    $namespaceName = Invoke-KubectlCapture @("get", "namespace", $Namespace, "-o", "jsonpath={.metadata.name}")
    if (($namespaceName -join "") -ne $Namespace) {
        throw "namespace guard failed"
    }
}

function Remove-VerifiedTemporaryDirectory {
    if (-not $script:TemporaryDirectory -or -not (Test-Path -LiteralPath $script:TemporaryDirectory)) {
        return
    }
    $resolved = (Resolve-Path -LiteralPath $script:TemporaryDirectory).Path
    $temporaryRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath())
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or $resolved -eq $temporaryRoot) {
        throw "refusing to remove non-temporary directory '$resolved'"
    }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}

function Export-ClientCertificates {
    $json = Invoke-KubectlCapture @("get", "secret", "task-platform-mtls", "-o", "json")
    $secret = ($json -join "") | ConvertFrom-Json
    New-Item -ItemType Directory -Path $script:CertificateDirectory | Out-Null
    foreach ($name in @("ca.crt", "worker.crt", "worker.key")) {
        $encoded = $secret.data.$name
        if ([string]::IsNullOrWhiteSpace($encoded)) {
            throw "task-platform-mtls is missing $name"
        }
        [System.IO.File]::WriteAllBytes((Join-Path $script:CertificateDirectory $name), [Convert]::FromBase64String($encoded))
    }
}

function Stop-PortForward {
    if ($script:PortForward -and -not $script:PortForward.HasExited) {
        Stop-Process -Id $script:PortForward.Id -Force
        $script:PortForward.WaitForExit()
    }
    $script:PortForward = $null
}

function Get-FreeTcpPort {
    $listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
    try {
        $listener.Start()
        return ([System.Net.IPEndPoint]$listener.LocalEndpoint).Port
    }
    finally {
        $listener.Stop()
    }
}

function Start-PortForward {
    Stop-PortForward
    $script:LocalPort = Get-FreeTcpPort
    $suffix = [Guid]::NewGuid().ToString("N")
    $stdout = Join-Path $script:TemporaryDirectory "port-forward-$suffix.out"
    $stderr = Join-Path $script:TemporaryDirectory "port-forward-$suffix.err"
    $script:PortForward = Start-Process -FilePath $script:KubectlExecutable -ArgumentList @(
        "--context", $ContextName,
        "--namespace", $Namespace,
        "port-forward", "service/coordinator", "$($script:LocalPort):8443"
    ) -PassThru -WindowStyle Hidden -RedirectStandardOutput $stdout -RedirectStandardError $stderr

    for ($attempt = 0; $attempt -lt 50; $attempt++) {
        if ($script:PortForward.HasExited) {
            $message = if (Test-Path -LiteralPath $stderr) { Get-Content -Raw -LiteralPath $stderr } else { "" }
            throw "Coordinator port-forward exited early: $message"
        }
        $client = New-Object System.Net.Sockets.TcpClient
        try {
            $pending = $client.BeginConnect("127.0.0.1", $script:LocalPort, $null, $null)
            if ($pending.AsyncWaitHandle.WaitOne(200) -and $client.Connected) {
                $client.EndConnect($pending)
                return
            }
        }
        catch {
        }
        finally {
            $client.Dispose()
        }
        Start-Sleep -Milliseconds 200
    }
    throw "Coordinator port-forward did not become ready within 10 seconds"
}

function Start-LabSession {
    Assert-LabScope
    $script:TemporaryDirectory = Join-Path ([System.IO.Path]::GetTempPath()) ("task-platform-faults-" + [Guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $script:TemporaryDirectory | Out-Null
    $script:CertificateDirectory = Join-Path $script:TemporaryDirectory "certs"
    $script:TaskctlExecutable = Join-Path $script:TemporaryDirectory "taskctl.exe"
    Export-ClientCertificates
    Push-Location -LiteralPath $RepositoryRoot
    try {
        Invoke-Checked $script:GoExecutable @("build", "-o", $script:TaskctlExecutable, "./cmd/taskctl")
    }
    finally {
        Pop-Location
    }
    Start-PortForward
}

function Invoke-Taskctl {
    param([string[]]$Arguments)

    $common = @(
        "--addr", "127.0.0.1:$($script:LocalPort)",
        "--ca-file", (Join-Path $script:CertificateDirectory "ca.crt"),
        "--cert-file", (Join-Path $script:CertificateDirectory "worker.crt"),
        "--key-file", (Join-Path $script:CertificateDirectory "worker.key"),
        "--rpc-timeout", "5s",
        "--output", "json"
    )
    $output = @(& $script:TaskctlExecutable @common @Arguments)
    if ($LASTEXITCODE -ne 0) {
        throw "taskctl $($Arguments[0]) failed with exit code $LASTEXITCODE"
    }
    return (($output -join "`n") | ConvertFrom-Json)
}

function Submit-DelayTasks {
    param([int]$Count = 3)

    $payloadFile = Join-Path $script:TemporaryDirectory "delay-task.json"
    $encoding = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($payloadFile, '{"delay":"45s","result":"fault-lab"}', $encoding)
    $tasks = @()
    for ($index = 0; $index -lt $Count; $index++) {
        $key = "k8s-fault-$Experiment-$([Guid]::NewGuid().ToString('N'))"
        $tasks += ,(Invoke-Taskctl @("submit", "--type", "debug.sleep.v1", "--idempotency-key", $key, "--payload-file", $payloadFile, "--max-attempts", "3"))
    }
    return $tasks
}

function Get-Task {
    param([string]$TaskID)

    return Invoke-Taskctl @("get", $TaskID)
}

function Wait-Tasks {
    param(
        [object[]]$Tasks,
        [string]$State,
        [int]$TimeoutSeconds
    )

    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    do {
        $current = @()
        foreach ($task in $Tasks) {
            $current += ,(Get-Task $task.task_id)
        }
        if (@($current | Where-Object { $_.state -ne $State }).Count -eq 0) {
            return $current
        }
        Start-Sleep -Milliseconds 250
    } while ([DateTime]::UtcNow -lt $deadline)
    $states = ($current | ForEach-Object { "$($_.state):$($_.attempt)/$($_.fencing_token)" }) -join ", "
    throw "tasks did not all reach $State within $TimeoutSeconds seconds; observed $states"
}

function Get-WorkerPods {
    return @(Invoke-KubectlCapture @("get", "pods", "-l", "app.kubernetes.io/name=worker", "-o", "name")) |
        Where-Object { -not [string]::IsNullOrWhiteSpace($_) } |
        ForEach-Object { $_ -replace "^pod/", "" } |
        Sort-Object
}

function Set-WorkerReplicas {
    param([int]$Replicas)

    Invoke-Kubectl @("scale", "deployment/worker", "--replicas=$Replicas")
    Invoke-Kubectl @("rollout", "status", "deployment/worker", "--timeout=180s")
}

function Set-CoordinatorReplicas {
    param([int]$Replicas)

    Invoke-Kubectl @("scale", "deployment/coordinator", "--replicas=$Replicas")
    Invoke-Kubectl @("rollout", "status", "deployment/coordinator", "--timeout=180s")
}

function Get-RedisPod {
    $pods = @(@(Invoke-KubectlCapture @("get", "pods", "-l", "app.kubernetes.io/name=redis", "-o", "name")) |
        Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
    )
    if ($pods.Count -ne 1) {
        throw "expected one Redis Pod, found $($pods.Count)"
    }
    return ($pods[0] -replace "^pod/", "")
}

function Get-DueScore {
    param([string]$RedisPod, [string]$TaskID)

    $output = @(Invoke-KubectlCapture @("exec", $RedisPod, "--", "redis-cli", "--raw", "ZSCORE", "task-platform:due", $TaskID))
    return ($output -join "").Trim()
}

function Assert-ReassignedAndSucceeded {
    param([object[]]$Before, [object[]]$After)

    $advanced = $false
    foreach ($task in $After) {
        $initial = $Before | Where-Object { $_.task_id -eq $task.task_id } | Select-Object -First 1
        if ($task.state -ne "Succeeded") {
            throw "task did not succeed"
        }
        if ($task.attempt -lt $initial.attempt -or $task.fencing_token -lt $initial.fencing_token) {
            throw "attempt or fencing token decreased"
        }
        if ($task.attempt -gt $initial.attempt -and $task.fencing_token -gt $initial.fencing_token) {
            $advanced = $true
        }
        Write-Host ("task {0}: {1} attempt={2} token={3}" -f $task.task_id, $task.state, $task.attempt, $task.fencing_token)
    }
    if (-not $advanced) {
        throw "no task advanced to a new attempt and fencing token"
    }
}

function Invoke-WorkerCrash {
    Set-WorkerReplicas 3
    $submitted = @(Submit-DelayTasks)
    $running = @(Wait-Tasks $submitted "Running" 30)
    $pods = @(Get-WorkerPods)
    if ($pods.Count -ne 3) {
        throw "expected 3 Worker Pods, found $($pods.Count)"
    }
    Write-Host "Force deleting Worker Pod $($pods[0])"
    Invoke-Kubectl @("delete", "pod", $pods[0], "--grace-period=0", "--force", "--wait=true")
    $completed = @(Wait-Tasks $running "Succeeded" 180)
    Assert-ReassignedAndSucceeded $running $completed
}

function Invoke-GracefulShutdown {
    Set-WorkerReplicas 3
    $submitted = @(Submit-DelayTasks)
    $running = @(Wait-Tasks $submitted "Running" 30)
    $pods = @(Get-WorkerPods)
    if ($pods.Count -ne 3) {
        throw "expected 3 Worker Pods, found $($pods.Count)"
    }

    $logOutput = Join-Path $script:TemporaryDirectory "graceful-worker.log"
    $logError = Join-Path $script:TemporaryDirectory "graceful-worker.err"
    $logProcess = Start-Process -FilePath $script:KubectlExecutable -ArgumentList @(
        "--context", $ContextName, "--namespace", $Namespace,
        "logs", "--follow", $pods[0]
    ) -PassThru -WindowStyle Hidden -RedirectStandardOutput $logOutput -RedirectStandardError $logError
    try {
        Start-Sleep -Milliseconds 500
        Write-Host "Gracefully deleting Worker Pod $($pods[0])"
        Invoke-Kubectl @("delete", "pod", $pods[0], "--grace-period=15", "--wait=true")
        for ($attempt = 0; $attempt -lt 50 -and -not $logProcess.HasExited; $attempt++) {
            Start-Sleep -Milliseconds 200
        }
        if (-not $logProcess.HasExited) {
            Stop-Process -Id $logProcess.Id -Force
            $logProcess.WaitForExit()
        }
    }
    finally {
        if (-not $logProcess.HasExited) {
            Stop-Process -Id $logProcess.Id -Force
        }
    }
    $logs = if (Test-Path -LiteralPath $logOutput) { Get-Content -Raw -LiteralPath $logOutput } else { "" }
    if ($logs -notmatch '"msg":"service stopped"' -or $logs -match '"msg":"service stopped with error"') {
        throw "Worker logs did not show an orderly shutdown"
    }
    $completed = @(Wait-Tasks $running "Succeeded" 180)
    Assert-ReassignedAndSucceeded $running $completed
}

function Invoke-CoordinatorRestart {
    Set-WorkerReplicas 3
    Set-CoordinatorReplicas 1
    $submitted = @(Submit-DelayTasks)
    $running = @(Wait-Tasks $submitted "Running" 30)

    Write-Host "Stopping Coordinator beyond the 12-second lease duration"
    Stop-PortForward
    Set-CoordinatorReplicas 0
    Start-Sleep -Seconds 15
    Set-CoordinatorReplicas 1
    Start-PortForward

    $completed = @(Wait-Tasks $running "Succeeded" 180)
    Assert-ReassignedAndSucceeded $running $completed
}

function Invoke-RedisRecovery {
    Set-WorkerReplicas 0
    $submitted = @(Submit-DelayTasks -Count 1)
    $task = $submitted[0]
    $redisPod = Get-RedisPod
    $score = Get-DueScore $redisPod $task.task_id
    if ([string]::IsNullOrWhiteSpace($score)) {
        throw "submitted task was not present in the Redis due index"
    }

    Write-Host "Clearing the disposable Redis projection"
    Invoke-Kubectl @("exec", $redisPod, "--", "redis-cli", "FLUSHALL")
    if (-not [string]::IsNullOrWhiteSpace((Get-DueScore $redisPod $task.task_id))) {
        throw "task remained in Redis after FLUSHALL"
    }

    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    do {
        Start-Sleep -Milliseconds 250
        $score = Get-DueScore $redisPod $task.task_id
        if (-not [string]::IsNullOrWhiteSpace($score)) {
            break
        }
    } while ([DateTime]::UtcNow -lt $deadline)
    if ([string]::IsNullOrWhiteSpace($score)) {
        throw "MySQL recovery scan did not rebuild the Redis due member"
    }
    Write-Host "Redis due member was rebuilt from MySQL"

    Set-WorkerReplicas 3
    $completed = @(Wait-Tasks $submitted "Succeeded" 120)
    foreach ($current in $completed) {
        Write-Host ("task {0}: {1} attempt={2} token={3}" -f $current.task_id, $current.state, $current.attempt, $current.fencing_token)
    }
}

function Invoke-FencingProbe {
    $previousAddress = $env:TASK_PLATFORM_E2E_COORDINATOR_ADDR
    $previousCertDirectory = $env:TASK_PLATFORM_E2E_CERT_DIR
    $previousRemoteFencing = $env:TASK_PLATFORM_REMOTE_FENCING
    try {
        $env:TASK_PLATFORM_E2E_COORDINATOR_ADDR = "127.0.0.1:$($script:LocalPort)"
        $env:TASK_PLATFORM_E2E_CERT_DIR = $script:CertificateDirectory
        $env:TASK_PLATFORM_REMOTE_FENCING = "1"
        Invoke-Checked $script:GoExecutable @(
            "test", "-count=1", "./internal/e2e",
            "-run", "^TestRemoteExpiredLeaseRejectsLateResultAndAllowsNewAttempt$"
        )
    }
    finally {
        $env:TASK_PLATFORM_E2E_COORDINATOR_ADDR = $previousAddress
        $env:TASK_PLATFORM_E2E_CERT_DIR = $previousCertDirectory
        $env:TASK_PLATFORM_REMOTE_FENCING = $previousRemoteFencing
    }
}

function Invoke-Acceptance {
    $experiments = @("worker", "coordinator", "redis", "fencing", "graceful")
    foreach ($name in $experiments) {
        Write-Host "Running $name experiment"
        & powershell -NoProfile -ExecutionPolicy Bypass -File $PSCommandPath $name
        if ($LASTEXITCODE -ne 0) {
            throw "$name experiment failed with exit code $LASTEXITCODE"
        }
    }
    Write-Host "Kubernetes fault acceptance passed: $($experiments -join ', ')"
}

$script:GoExecutable = Resolve-Executable "go"
$script:KubectlExecutable = Resolve-Executable "kubectl"
$script:KindExecutable = Resolve-Executable "kind"

Push-Location -LiteralPath $RepositoryRoot
try {
    if ($Experiment -eq "acceptance") {
        Assert-LabScope
        Invoke-Acceptance
    }
    else {
        Start-LabSession
        switch ($Experiment) {
            "worker" { Invoke-WorkerCrash }
            "coordinator" { Invoke-CoordinatorRestart }
            "redis" { Invoke-RedisRecovery }
            "fencing" { Invoke-FencingProbe }
            "graceful" { Invoke-GracefulShutdown }
        }
    }
}
finally {
    try {
        Set-WorkerReplicas 3
    }
    catch {
        Write-Warning "failed to restore Worker replicas: $_"
    }
    try {
        Set-CoordinatorReplicas 1
    }
    catch {
        Write-Warning "failed to restore Coordinator replicas: $_"
    }
    Stop-PortForward
    Remove-VerifiedTemporaryDirectory
    Pop-Location
}
