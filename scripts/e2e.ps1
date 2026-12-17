<#
.SYNOPSIS
    End-to-end smoke test: admin -> room -> peminjam books -> pengelola approves -> notifications.

.DESCRIPTION
    Talks to a running API (and worker) over HTTP only. Every run creates its own data
    (unique suffix), so nothing needs to be cleaned up and runs never collide.

    Flow:
      1. health check
      2. admin logs in, creates a room
      3. registers a peminjam and a pengelola candidate; admin promotes the candidate
         (the candidate logs in again, because the role lives inside the token)
      4. peminjam books the room (pending), availability shows it, overlap is refused,
         peminjam cannot approve
      5. pengelola approves
      6. worker delivers two notifications to the peminjam (pending, approved)
      7. unread count, mark one read, mark all read
      8. booking history and status log
      9. refresh token rotation and logout

    The API and the worker must both be running. For the test databases start them with
    APP_ENV=test (see README, "Integration test"); this script does not check which
    database the API uses, so point it at the stack you intend to write to.

    Admin credentials come from -AdminEmail/-AdminPassword, then the TEST_ADMIN_EMAIL /
    TEST_ADMIN_PASSWORD environment variables, then the .env file in the project root.
    The base URL comes from -BaseUrl, then TEST_API_URL (environment or .env) + /api/v1,
    then http://127.0.0.1:8080/api/v1.

.EXAMPLE
    .\scripts\e2e.ps1
.EXAMPLE
    .\scripts\e2e.ps1 -BaseUrl http://127.0.0.1:8081/api/v1
#>
[CmdletBinding()]
param(
    [string]$BaseUrl,
    [string]$AdminEmail,
    [string]$AdminPassword,
    [int]$NotifTimeoutSec = 20
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$script:failed = 0
$script:total = 0

# --- configuration -------------------------------------------------------------------

function Read-DotEnv([string]$Key) {
    $path = Join-Path $root '.env'
    if (-not (Test-Path -LiteralPath $path)) { return $null }
    foreach ($line in Get-Content -LiteralPath $path) {
        if ($line -match '^\s*#' -or $line -notmatch '=') { continue }
        $k, $v = $line -split '=', 2
        if ($k.Trim() -eq $Key) { return $v.Trim().Trim('"').Trim("'") }
    }
    return $null
}

function Get-Setting([string]$Key) {
    $fromEnv = [Environment]::GetEnvironmentVariable($Key)
    if ($fromEnv) { return $fromEnv }
    return Read-DotEnv $Key
}

if (-not $AdminEmail)    { $AdminEmail    = Get-Setting 'TEST_ADMIN_EMAIL' }
if (-not $AdminPassword) { $AdminPassword = Get-Setting 'TEST_ADMIN_PASSWORD' }
if (-not $BaseUrl) {
    $apiUrl = Get-Setting 'TEST_API_URL'
    if (-not $apiUrl) { $apiUrl = 'http://127.0.0.1:8080' }
    $BaseUrl = $apiUrl.TrimEnd('/') + '/api/v1'
}
$BaseUrl = $BaseUrl.TrimEnd('/')
if (-not $AdminEmail -or -not $AdminPassword) {
    Write-Host 'e2e: admin credentials not found (use -AdminEmail/-AdminPassword or set TEST_ADMIN_* in .env)' -ForegroundColor Red
    exit 2
}

# --- helpers ---------------------------------------------------------------------------

$isCore = $PSVersionTable.PSVersion.Major -ge 7

# Sends one request and never throws on an HTTP error status.
function Invoke-Api {
    param(
        [Parameter(Mandatory)][string]$Method,
        [Parameter(Mandatory)][string]$Path,
        $Body = $null,
        [string]$Token = $null
    )
    $req = @{
        Method          = $Method
        Uri             = "$BaseUrl$Path"
        Headers         = @{}
        UseBasicParsing = $true
    }
    if ($Token) { $req.Headers['Authorization'] = "Bearer $Token" }
    if ($null -ne $Body) {
        $req.Body = [System.Text.Encoding]::UTF8.GetBytes(($Body | ConvertTo-Json -Depth 5 -Compress))
        $req.ContentType = 'application/json'
    }
    if ($isCore) { $req.SkipHttpErrorCheck = $true }

    $code = 0
    $text = ''
    try {
        $resp = Invoke-WebRequest @req
        $code = [int]$resp.StatusCode
        $text = [string]$resp.Content
    } catch {
        if (-not $_.Exception.Response) { throw }   # connection failure: stop the run
        $code = [int]$_.Exception.Response.StatusCode
        $stream = $_.Exception.Response.GetResponseStream()
        $text = (New-Object System.IO.StreamReader($stream)).ReadToEnd()
    }
    $json = $null
    if ($text) { try { $json = $text | ConvertFrom-Json } catch { } }
    $data = $null
    if ($json) { $data = $json.data }
    return [pscustomobject]@{ Code = $code; Json = $json; Data = $data; Raw = $text }
}

function Assert-That([string]$Name, [bool]$Ok, [string]$Detail = '') {
    $script:total++
    if ($Ok) {
        Write-Host "  PASS  $Name" -ForegroundColor Green
    } else {
        $script:failed++
        Write-Host "  FAIL  $Name  $Detail" -ForegroundColor Red
    }
}

function Write-Step([string]$Title) { Write-Host "`n== $Title" -ForegroundColor Cyan }

function Get-Login([string]$Email, [string]$Password) {
    Invoke-Api POST '/auth/login' @{ email = $Email; password = $Password }
}

# --- preflight ---------------------------------------------------------------------------

Write-Host "e2e: base url $BaseUrl"
try {
    $health = Invoke-Api GET '/health'
} catch {
    Write-Host "e2e: cannot reach $BaseUrl ($($_.Exception.Message))" -ForegroundColor Red
    exit 2
}
if ($health.Code -ne 200) {
    Write-Host "e2e: /health returned $($health.Code); is the database up?" -ForegroundColor Red
    exit 2
}

$run = Get-Date -Format 'MMddHHmmss'
$password = 'rahasia123'
$userEmail = "e2e.peminjam.$run@example.test"
$mgrEmail = "e2e.pengelola.$run@example.test"

# --- 1. admin and room -------------------------------------------------------------------

Write-Step 'Admin: login and create a room'
$admin = Get-Login $AdminEmail $AdminPassword
Assert-That 'admin login (200)' ($admin.Code -eq 200) "got $($admin.Code) $($admin.Raw)"
if ($admin.Code -ne 200) {
    Write-Host 'e2e: no admin account; was the API started with TEST_ADMIN_* set?' -ForegroundColor Red
    exit 1
}
$adminToken = $admin.Data.access_token

$roomCode = "E2E$run"
$room = Invoke-Api POST '/rooms' @{ code = $roomCode; name = "Ruang E2E $run"; building = 'Gedung E2E'; capacity = 30 } $adminToken
Assert-That 'admin creates room (201)' ($room.Code -eq 201) "got $($room.Code) $($room.Raw)"
$roomId = $room.Data.id

# --- 2. users ----------------------------------------------------------------------------

Write-Step 'Users: register, promote, login'
$u = Invoke-Api POST '/auth/register' @{ name = 'Peminjam E2E'; email = $userEmail; password = $password }
$m = Invoke-Api POST '/auth/register' @{ name = 'Pengelola E2E'; email = $mgrEmail; password = $password }
Assert-That 'register peminjam (201, role peminjam)' ($u.Code -eq 201 -and $u.Data.role -eq 'peminjam') "got $($u.Code)"
Assert-That 'register pengelola candidate (201)' ($m.Code -eq 201) "got $($m.Code)"
$userId = $u.Data.id
$mgrId = $m.Data.id

$userTokenEarly = (Get-Login $userEmail $password).Data.access_token
$deny = Invoke-Api PATCH "/users/$mgrId/role" @{ role = 'pengelola' } $userTokenEarly
Assert-That 'peminjam cannot change roles (403)' ($deny.Code -eq 403) "got $($deny.Code)"

$promote = Invoke-Api PATCH "/users/$mgrId/role" @{ role = 'pengelola' } $adminToken
Assert-That 'admin promotes to pengelola (200)' ($promote.Code -eq 200 -and $promote.Data.role -eq 'pengelola') "got $($promote.Code)"

# The role is inside the token, so log in again after the promotion.
$mgrLogin = Get-Login $mgrEmail $password
$userLogin = Get-Login $userEmail $password
Assert-That 'pengelola and peminjam logged in' ($mgrLogin.Code -eq 200 -and $userLogin.Code -eq 200)
$mgrToken = $mgrLogin.Data.access_token
$userToken = $userLogin.Data.access_token
Assert-That 'login returns a refresh token' ([bool]$userLogin.Data.refresh_token)

$me = Invoke-Api GET '/auth/me' $null $mgrToken
Assert-That '/auth/me reports pengelola' ($me.Code -eq 200 -and $me.Data.role -eq 'pengelola')

# --- 3. booking ---------------------------------------------------------------------------

Write-Step 'Peminjam: look at the room and book it'
$list = Invoke-Api GET '/rooms' $null $userToken
Assert-That 'room is listed for peminjam' ($list.Code -eq 200 -and (@($list.Data) | Where-Object { $_.id -eq $roomId }))

$day = (Get-Date).AddDays(1).ToString('yyyy-MM-dd')
$start = "${day}T10:00:00+07:00"
$end = "${day}T12:00:00+07:00"
$book = Invoke-Api POST '/bookings' @{ room_id = $roomId; purpose = 'E2E test'; start_time = $start; end_time = $end } $userToken
Assert-That 'peminjam books the room (201, pending)' ($book.Code -eq 201 -and $book.Data.status -eq 'pending') "got $($book.Code) $($book.Raw)"
$bookingId = $book.Data.id

$avail = Invoke-Api GET "/rooms/$roomId/availability?date=$day" $null $userToken
Assert-That 'availability shows the booking' ($avail.Code -eq 200 -and (@($avail.Data.booked) | Where-Object { $_.booking_id -eq $bookingId }))

$overlap = Invoke-Api POST '/bookings' @{ room_id = $roomId; purpose = 'bentrok'; start_time = "${day}T11:00:00+07:00"; end_time = "${day}T13:00:00+07:00" } $userToken
Assert-That 'overlapping booking is refused (409)' ($overlap.Code -eq 409) "got $($overlap.Code)"

$adjacent = Invoke-Api POST '/bookings' @{ room_id = $roomId; purpose = 'berurutan'; start_time = "${day}T12:00:00+07:00"; end_time = "${day}T14:00:00+07:00" } $userToken
Assert-That 'back-to-back booking is allowed (201)' ($adjacent.Code -eq 201) "got $($adjacent.Code)"

$selfApprove = Invoke-Api PATCH "/bookings/$bookingId/approve" $null $userToken
Assert-That 'peminjam cannot approve (403)' ($selfApprove.Code -eq 403) "got $($selfApprove.Code)"

# --- 4. approval ---------------------------------------------------------------------------

Write-Step 'Pengelola: review and approve'
$all = Invoke-Api GET "/bookings?status=pending&room_id=$roomId" $null $mgrToken
Assert-That 'pengelola sees the pending booking' ($all.Code -eq 200 -and (@($all.Data) | Where-Object { $_.id -eq $bookingId }))

$approve = Invoke-Api PATCH "/bookings/$bookingId/approve" @{ note = 'disetujui e2e' } $mgrToken
Assert-That 'pengelola approves (200, approved)' ($approve.Code -eq 200 -and $approve.Data.status -eq 'approved') "got $($approve.Code) $($approve.Raw)"

$again = Invoke-Api PATCH "/bookings/$bookingId/approve" $null $mgrToken
Assert-That 'approving twice is refused (409)' ($again.Code -eq 409) "got $($again.Code)"

# --- 5. notifications -----------------------------------------------------------------------

Write-Step 'Peminjam: notifications (the worker must be running)'
$deadline = (Get-Date).AddSeconds($NotifTimeoutSec)
$mine = @()
do {
    $n = Invoke-Api GET '/notifications' $null $userToken
    $mine = @($n.Data) | Where-Object { $_ -and $_.booking_id -eq $bookingId }
    $haveBoth = (@($mine | Where-Object { $_.status -eq 'pending' }).Count -ge 1) -and (@($mine | Where-Object { $_.status -eq 'approved' }).Count -ge 1)
    if (-not $haveBoth) { Start-Sleep -Milliseconds 500 }
} while (-not $haveBoth -and (Get-Date) -lt $deadline)

Assert-That "'pending' notification delivered" (@($mine | Where-Object { $_.status -eq 'pending' }).Count -eq 1) 'is the worker running?'
Assert-That "'approved' notification delivered" (@($mine | Where-Object { $_.status -eq 'approved' }).Count -eq 1) 'is the worker running?'

$approvedNotif = $mine | Where-Object { $_.status -eq 'approved' } | Select-Object -First 1
if ($approvedNotif) {
    Assert-That 'notification belongs to the peminjam and is unread' ($approvedNotif.user_id -eq $userId -and $approvedNotif.is_read -eq $false)
}

$mgrNotifs = Invoke-Api GET '/notifications' $null $mgrToken
Assert-That 'pengelola does not receive the peminjam notifications' ($mgrNotifs.Code -eq 200 -and -not (@($mgrNotifs.Data) | Where-Object { $_ -and $_.booking_id -eq $bookingId }))

$count = Invoke-Api GET '/notifications/unread-count' $null $userToken
Assert-That 'unread count is at least 2' ($count.Code -eq 200 -and $count.Data.count -ge 2) "got $($count.Raw)"

$unreadOnly = Invoke-Api GET '/notifications?is_read=false' $null $userToken
Assert-That 'unread filter returns them' ($unreadOnly.Code -eq 200 -and @($unreadOnly.Data).Count -ge 2)

if ($approvedNotif) {
    $read = Invoke-Api PATCH "/notifications/$($approvedNotif.id)/read" $null $userToken
    Assert-That 'mark one notification read (200)' ($read.Code -eq 200 -and $read.Data.is_read -eq $true) "got $($read.Code)"
    $foreign = Invoke-Api PATCH "/notifications/$($approvedNotif.id)/read" $null $mgrToken
    Assert-That "another user cannot touch it (404)" ($foreign.Code -eq 404) "got $($foreign.Code)"
}

$readAll = Invoke-Api PATCH '/notifications/read-all' $null $userToken
Assert-That 'mark all read (200)' ($readAll.Code -eq 200) "got $($readAll.Code)"
$count2 = Invoke-Api GET '/notifications/unread-count' $null $userToken
Assert-That 'unread count is 0' ($count2.Code -eq 200 -and $count2.Data.count -eq 0) "got $($count2.Raw)"

# --- 6. history and logs ------------------------------------------------------------------------

Write-Step 'History and status log'
$hist = Invoke-Api GET '/bookings/mine?status=approved' $null $userToken
Assert-That 'my approved bookings include it' ($hist.Code -eq 200 -and (@($hist.Data) | Where-Object { $_.id -eq $bookingId -and $_.room_code -eq $roomCode }))

$logs = Invoke-Api GET "/bookings/$bookingId/logs" $null $userToken
Assert-That 'owner reads the status log (create, approve)' ($logs.Code -eq 200 -and @($logs.Data).Count -eq 2 -and $logs.Data[1].to_status -eq 'approved') "got $($logs.Raw)"

$adminLogs = Invoke-Api GET "/bookings/$bookingId/logs" $null $adminToken
Assert-That 'admin cannot read booking logs (403)' ($adminLogs.Code -eq 403) "got $($adminLogs.Code)"

# --- 7. cancel and notification for it ------------------------------------------------------------

Write-Step 'Peminjam cancels the second booking'
$cancel = Invoke-Api PATCH "/bookings/$($adjacent.Data.id)/cancel" $null $userToken
Assert-That 'owner cancels (200, cancelled)' ($cancel.Code -eq 200 -and $cancel.Data.status -eq 'cancelled') "got $($cancel.Code)"

$deadline = (Get-Date).AddSeconds($NotifTimeoutSec)
$cancelNotif = $null
do {
    $n = Invoke-Api GET '/notifications' $null $userToken
    $cancelNotif = @($n.Data) | Where-Object { $_ -and $_.booking_id -eq $adjacent.Data.id -and $_.status -eq 'cancelled' } | Select-Object -First 1
    if (-not $cancelNotif) { Start-Sleep -Milliseconds 500 }
} while (-not $cancelNotif -and (Get-Date) -lt $deadline)
Assert-That "'cancelled' notification delivered" ($null -ne $cancelNotif) 'is the worker running?'

# --- 8. refresh and logout -------------------------------------------------------------------------

Write-Step 'Session: refresh and logout'
$ref = Invoke-Api POST '/auth/refresh' @{ refresh_token = $userLogin.Data.refresh_token }
Assert-That 'refresh returns a new pair (200)' ($ref.Code -eq 200 -and $ref.Data.refresh_token -and $ref.Data.refresh_token -ne $userLogin.Data.refresh_token) "got $($ref.Code)"

$logout = Invoke-Api POST '/auth/logout' @{ refresh_token = $ref.Data.refresh_token } $ref.Data.access_token
Assert-That 'logout (204)' ($logout.Code -eq 204) "got $($logout.Code)"

$after = Invoke-Api POST '/auth/refresh' @{ refresh_token = $ref.Data.refresh_token }
Assert-That 'refresh after logout is refused (401)' ($after.Code -eq 401) "got $($after.Code)"

# --- summary -----------------------------------------------------------------------------------------

Write-Host ''
if ($script:failed -gt 0) {
    Write-Host "e2e: $($script:failed) of $($script:total) checks failed" -ForegroundColor Red
    exit 1
}
Write-Host "e2e: all $($script:total) checks passed" -ForegroundColor Green
exit 0
