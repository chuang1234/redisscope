# 创建 GitHub Release 并上传资产
#
# 顺序很重要：先传 RedisScope.exe，最后传 latest.json。
# 因为 latest.json 一出现，正在运行的客户端就会查到新版本并去下 exe；
# 若 exe 还没传完，用户会拿到 404。
#
# 前提：本地已 commit 并 push，且 tag v<Version> 已 push 到远端。
#
# 用法（项目根目录）：
#   pwsh -File scripts\publish-release.ps1 -Version 0.3.1
#
# 令牌取自 git 凭证助手（不落盘、不出现在命令行参数里）。

param(
  [Parameter(Mandatory = $true)][string]$Version,
  [string]$Repo = "chuang1234/redisscope",
  [string]$Notes = "RELEASE_NOTES.md",
  [string]$Exe = "build\bin\RedisScope.exe",
  [string]$Sums = "build\bin\SHA256SUMS.txt",
  [string]$Manifest = "build\bin\latest.json",
  [string]$Title = ""
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
  $cleanVersion = $Version.Trim().TrimStart('v', 'V')
  $tag = "v$cleanVersion"
  if (-not $Title) { $Title = "RedisScope v$cleanVersion" }

  foreach ($f in @($Exe, $Sums, $Manifest, $Notes)) {
    if (-not (Test-Path -LiteralPath $f)) { throw "缺少文件：$f" }
  }

  # tag 必须在远端存在，否则 Release 会指到一个不存在的提交
  $env:GIT_TERMINAL_PROMPT = "0"
  $remoteTag = git ls-remote --tags origin "refs/tags/$tag" 2>&1
  if (-not $remoteTag) { throw "远端没有 tag $tag，先执行：git tag -a $tag -m `"...`" ; git push origin $tag" }
  Write-Output "远端 tag: $remoteTag"

  # 取令牌：git credential fill，不打印
  $cred = "protocol=https`nhost=github.com`n" | git credential fill
  $token = ($cred | Select-String -Pattern '^password=' | Select-Object -First 1).ToString() -replace '^password=', ''
  if (-not $token) { throw "git 凭证里没有 github.com 的 password" }

  $headers = @{
    Authorization = "Bearer $token"
    "User-Agent"  = "RedisScope-release"
    Accept        = "application/vnd.github+json"
  }

  # 已存在同名 Release 就不再创建，避免重名冲突（404 属正常：还没发布过）
  $existing = $null
  try {
    $existing = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/tags/$tag" -Headers $headers -Method Get
  }
  catch {
    $existing = $null
  }
  if ($existing) {
    throw "Release $tag 已存在（id=$($existing.id)）。要重传资产请先在网页上删除该 Release。"
  }

  # 正文去掉首行 H1，标题单独放在 name 里，避免页面重复
  $bodyLines = Get-Content -LiteralPath $Notes -Encoding utf8
  if ($bodyLines.Count -gt 0 -and $bodyLines[0] -match '^#\s') {
    $bodyLines = $bodyLines | Select-Object -Skip 1
  }
  $body = ($bodyLines -join "`n").Trim()

  $payload = @{
    tag_name         = $tag
    target_commitish = "master"
    name             = $Title
    body             = $body
    draft            = $false
    prerelease       = $false
  } | ConvertTo-Json -Depth 3

  $release = Invoke-RestMethod `
    -Uri "https://api.github.com/repos/$Repo/releases" `
    -Method Post `
    -Headers $headers `
    -ContentType "application/json; charset=utf-8" `
    -Body ([System.Text.Encoding]::UTF8.GetBytes($payload))
  Write-Output "Release 已创建：id=$($release.id) $($release.html_url)"

  # 用 curl 上传大文件，避免整个 exe 读进内存；
  # 令牌写进临时 config 文件，不出现在命令行参数里。
  $cfg = Join-Path $env:TEMP ("rs-pub-" + [guid]::NewGuid().ToString("N") + ".cfg")
  @(
    "header = `"Authorization: Bearer $token`"",
    "header = `"User-Agent: RedisScope-release`""
  ) | Out-File -LiteralPath $cfg -Encoding ascii

  $pairs = @(
    @{ Path = $Exe; Name = "RedisScope.exe" },
    @{ Path = $Sums; Name = "SHA256SUMS.txt" },
    @{ Path = $Manifest; Name = "latest.json" }   # 必须最后
  )

  try {
    foreach ($p in $pairs) {
      $url = "https://uploads.github.com/repos/$Repo/releases/$($release.id)/assets?name=$($p.Name)"
      $raw = curl.exe -sS -X POST --config $cfg -H "Content-Type: application/octet-stream" --data-binary "@$($p.Path)" $url 2>&1
      $asset = $null
      try { $asset = $raw | ConvertFrom-Json } catch { }
      if (-not $asset -or $asset.state -ne "uploaded") {
        throw "上传 $($p.Name) 失败：$raw"
      }
      $size = if ($asset.size) { $asset.size } else { 0 }
      Write-Output ("  ✓ {0}  state={1}  size={2}  digest={3}" -f $asset.name, $asset.state, $size, $asset.digest)
    }
  }
  finally {
    Remove-Item -LiteralPath $cfg -Force -ErrorAction SilentlyContinue
  }

  $final = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/$($release.id)" -Headers $headers -Method Get
  Write-Output ""
  Write-Output "Release: $($final.html_url)"
  Write-Output "资产清单："
  $final.assets | ForEach-Object { Write-Output ("  - " + $_.name + "  " + $_.size + "  " + $_.digest) }
}
finally {
  Pop-Location
}
