<#
.SYNOPSIS
    Attach only explicitly allowlisted physical disks to the WSL2 VM.

.DESCRIPTION
    Replaces Mount-Kubuntu.ps1 from Handbook Ch 3, which attached
    PHYSICALDRIVE1 and PHYSICALDRIVE2 unconditionally. Two defects in that
    script:

      1. PHYSICALDRIVE1 is the Samsung 860 EVO, which carries the Linux root
         filesystem, /boot/efi and the credential store. `wsl --mount --bare`
         hands the whole block device to the WSL2 VM, where root is one `sudo`
         away and reads any file on the mounted ext4 regardless of mode. That
         makes /etc/credstore and step-ca's root key readable from Windows, and
         writable too. Risk Register section 11.

      2. Windows disk indices are not stable. Selecting by PHYSICALDRIVE<n>
         means a hardware change silently re-points the passthrough at a
         different disk. This script selects by serial number.

    Nothing is attached until $AllowedSerials is filled in. That is deliberate:
    which volumes may cross the OS boundary is a policy decision for the
    operator, and no data-classification policy exists yet for this host.

    Build the allowlist from the Linux side, which is the only place that knows
    what each disk carries:
        sudo bash check-cross-os-exposure.sh

.PARAMETER List
    Enumerate the physical disks Windows can see, with serials, and exit.
    Use this to correlate with the Linux output: Windows and Linux sometimes
    report the same drive's serial with different padding or byte order.

.PARAMETER WhatIf
    Print what would be attached and change nothing.

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1 -List
    powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1 -WhatIf
    powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1

.NOTES
    Source of record: src/wsl-mount/ in the Sovereign AI Workstation vault.
    Requires an elevated shell (wsl --mount does).
    Status: NOT yet run. No Windows host was available to test against.
#>

[CmdletBinding()]
param(
    [switch]$List,
    [switch]$WhatIf
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

# ---------------------------------------------------------------------------
# POLICY. Serial numbers of disks that may be attached to the WSL2 VM.
# Empty means nothing is attached. Fill this in only from the output of
# check-cross-os-exposure.sh, and only with disks it classifies [shareable].
#
# Remember: --bare exposes EVERY partition on the disk. The allowlist is
# per-disk, not per-partition. A disk that holds one shareable volume and one
# sensitive volume is not shareable.
# ---------------------------------------------------------------------------
$AllowedSerials = @(
    # 'S4EWNX0N123456'   # example: /dev/sdX  Samsung XXX — /srv/datalake only
)

# Defence in depth: never attach these, even if they appear above by mistake.
# Add the root disk's serial here once known.
$DeniedSerials = @(
)

# ---------------------------------------------------------------------------

function Test-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    (New-Object Security.Principal.WindowsPrincipal $id).IsInRole(
        [Security.Principal.WindowsBuiltinRole]::Administrator)
}

function Get-PhysicalDisks {
    $systemDiskNumber = $null
    try {
        $systemDiskNumber = (Get-Partition -DriveLetter C -ErrorAction Stop).DiskNumber
    } catch {
        Write-Warning "Could not determine the Windows system disk; it will not be auto-excluded."
    }

    Get-CimInstance -ClassName Win32_DiskDrive | ForEach-Object {
        [pscustomobject]@{
            Index    = $_.Index
            DeviceID = $_.DeviceID
            Model    = $_.Model
            Serial   = ($_.SerialNumber | ForEach-Object { $_.Trim() })
            SizeGB   = [math]::Round($_.Size / 1GB, 1)
            IsSystem = ($null -ne $systemDiskNumber -and $_.Index -eq $systemDiskNumber)
        }
    }
}

if (-not (Test-Admin)) {
    Write-Error "Run this from an elevated PowerShell. 'wsl --mount' requires Administrator."
    exit 2
}

$disks = Get-PhysicalDisks

if ($List) {
    Write-Host "`nPhysical disks visible to Windows:`n"
    $disks | Sort-Object Index | Format-Table Index, DeviceID, Model, Serial, SizeGB, IsSystem -AutoSize
    Write-Host "Correlate these serials with 'sudo bash check-cross-os-exposure.sh' on the Linux side."
    Write-Host "Windows may pad or byte-swap a serial that Linux reports differently. Match on"
    Write-Host "Model plus size when the serials do not agree, and record the decision.`n"
    exit 0
}

if ($AllowedSerials.Count -eq 0) {
    Write-Host ""
    Write-Warning "No disks are allowlisted, so nothing was attached."
    Write-Host @"
This is the intended default, not a failure.

To share a disk with Windows:
  1. On Linux:   sudo bash check-cross-os-exposure.sh
  2. Take only the serials it marks [shareable] and paste them into
     `$AllowedSerials in this script.
  3. Add the root disk's serial to `$DeniedSerials.
  4. Re-run with -WhatIf, then without.

Before doing any of that, check whether you need WSL at all. Volumes this
script's section 2 output lists as [native] - ntfs3, vfat, exfat - are read by
Windows directly, with no passthrough and no raw block access.

"@
    exit 1
}

$attached = 0
$skipped  = 0
$failed   = 0

foreach ($serial in $AllowedSerials) {
    $serial = $serial.Trim()
    if ([string]::IsNullOrWhiteSpace($serial)) { continue }

    if ($DeniedSerials -contains $serial) {
        Write-Warning "DENIED by policy, not attaching: $serial"
        $skipped++
        continue
    }

    $match = $disks | Where-Object { $_.Serial -eq $serial }

    if (-not $match) {
        Write-Warning "No disk with serial '$serial' is present. Not attaching anything for it."
        $skipped++
        continue
    }
    if ($match.Count -gt 1) {
        Write-Warning "Serial '$serial' matches $($match.Count) disks. Refusing, ambiguous."
        $skipped++
        continue
    }
    if ($match.IsSystem) {
        Write-Warning "Serial '$serial' is the Windows system disk. Refusing."
        $skipped++
        continue
    }

    $label = "$($match.DeviceID)  $($match.Model)  $($match.SizeGB) GB  serial=$serial"

    if ($WhatIf) {
        Write-Host "WhatIf: would run  wsl --mount $($match.DeviceID) --bare"
        Write-Host "        $label"
        continue
    }

    Write-Host "Attaching $label"
    $out = & wsl.exe --mount $match.DeviceID --bare 2>&1
    $code = $LASTEXITCODE

    if ($code -eq 0) {
        Write-Host "  attached."
        $attached++
    } elseif ($out -match 'already attached|WSL_E_DISK_ALREADY_ATTACHED') {
        Write-Host "  already attached; nothing to do."
        $attached++
    } else {
        Write-Warning "  failed (exit $code): $out"
        $failed++
    }
}

if (-not $WhatIf) {
    Write-Host "`nAttached: $attached   Skipped: $skipped   Failed: $failed"
    Write-Host "Detach with:  wsl --unmount <DeviceID>    (or 'wsl --unmount' for all)"
}

if ($failed -gt 0) { exit 3 }
exit 0
