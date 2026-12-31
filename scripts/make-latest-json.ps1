# 生成随 Release 上传的 latest.json
#
# 用途：RedisScope 的「检查更新」优先读这个清单拿版本说明与 sha256。
# 它走 Release 下载通道（.../releases/latest/download/latest.json），
# 不消耗 GitHub API 那 60 次/小时的未认证配额，所以国内网络下更可靠。
#
# 用法（在项目根目录）：
#   pwsh -File scripts\make-latest-json.ps1 -Version 0.3.1
#   pwsh -File scripts\make-latest-json.ps1 -Version 0.3.1 -Exe build\bin\RedisScope.exe -Notes RELEASE_NOTES.md -Out build\bin\latest.json
#
# 发布顺序（缺一不可）：
#   1) wails build                      # 重新构建 exe
#   2) 本脚本生成 latest.json            # 与 exe 同一份源码
#   3) 上传三个资产：RedisScope.exe、SHA256SUMS.txt、latest.json
#   4) tag 必须是 v<Version>，且该 Release 标记为 latest（不要同时留着更新的草稿/draft）

param(
  [Parameter(Mandatory = $true)][string]$Version,
  [string]$Exe = "build\bin\RedisScope.exe",
  [string]$Notes = "RELEASE_NOTES.md",
  [string]$Out = "build\bin\latest.json",
  [string]$Repo = "chuang1234/redisscope",
  [string]$AssetName = "RedisScope.exe"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
  if (-not (Test-Path -LiteralPath $Exe)) {
    throw "找不到 exe：$Exe（先跑 wails build）"
  }
  $exeItem = Get-Item -LiteralPath $Exe
  $hash = (Get-FileHash -LiteralPath $Exe -Algorithm SHA256).Hash.ToLower()
  $cleanVersion = $Version.Trim().TrimStart('v', 'V')

  $notesText = ""
  if ($Notes -and (Test-Path -LiteralPath $Notes)) {
    $notesText = (Get-Content -LiteralPath $Notes -Raw -Encoding utf8).Trim()
  }

  $manifest = [ordered]@{
    version  = $cleanVersion
    pub_date = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    notes    = $notesText
    asset    = $AssetName
    url      = "https://github.com/$Repo/releases/download/v$cleanVersion/$AssetName"
    size     = $exeItem.Length
    sha256   = $hash
  }

  $json = $manifest | ConvertTo-Json -Depth 4
  # UTF-8 无 BOM：JSON 规范不允许 BOM，Go 那边按标准解析
  [System.IO.File]::WriteAllText((Resolve-Path -LiteralPath (Split-Path -Parent $Out)).Path + "\" + (Split-Path -Leaf $Out), $json, (New-Object System.Text.UTF8Encoding($false)))

  Write-Output "latest.json 已生成：$Out"
  Write-Output "  version = $cleanVersion"
  Write-Output "  size    = $($exeItem.Length)"
  Write-Output "  sha256  = $hash"
  Write-Output "  url     = $($manifest.url)"
}
finally {
  Pop-Location
}
