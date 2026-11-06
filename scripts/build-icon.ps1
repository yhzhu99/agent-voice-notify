[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

$repo = Split-Path -Parent $PSScriptRoot
$assets = Join-Path $repo "assets"
$web = Join-Path $repo "web"
New-Item -ItemType Directory -Force -Path $assets | Out-Null

function New-RoundedPath {
    param(
        [System.Drawing.RectangleF]$Rect,
        [float]$Radius
    )
    $path = New-Object System.Drawing.Drawing2D.GraphicsPath
    $diameter = $Radius * 2
    $path.AddArc($Rect.X, $Rect.Y, $diameter, $diameter, 180, 90)
    $path.AddArc($Rect.Right - $diameter, $Rect.Y, $diameter, $diameter, 270, 90)
    $path.AddArc($Rect.Right - $diameter, $Rect.Bottom - $diameter, $diameter, $diameter, 0, 90)
    $path.AddArc($Rect.X, $Rect.Bottom - $diameter, $diameter, $diameter, 90, 90)
    $path.CloseFigure()
    return $path
}

$master = New-Object System.Drawing.Bitmap(256, 256, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
$graphics = [System.Drawing.Graphics]::FromImage($master)
$graphics.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
$graphics.Clear([System.Drawing.Color]::Transparent)

$backgroundPath = New-RoundedPath -Rect (New-Object System.Drawing.RectangleF(6, 6, 244, 244)) -Radius 56
$background = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 15, 20, 28))
$graphics.FillPath($background, $backgroundPath)

$border = New-Object System.Drawing.Pen([System.Drawing.Color]::FromArgb(255, 42, 52, 65), 3)
$graphics.DrawPath($border, $backgroundPath)

$accent = [System.Drawing.Color]::FromArgb(255, 90, 169, 255)
$bodyPoints = @(
    [System.Drawing.PointF]::new(58, 108),
    [System.Drawing.PointF]::new(102, 108),
    [System.Drawing.PointF]::new(146, 70),
    [System.Drawing.PointF]::new(146, 186),
    [System.Drawing.PointF]::new(102, 148),
    [System.Drawing.PointF]::new(58, 148)
)
$body = New-Object System.Drawing.SolidBrush($accent)
$graphics.FillPolygon($body, $bodyPoints)

$wavePen = New-Object System.Drawing.Pen($accent, 13)
$wavePen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
$wavePen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
$graphics.DrawArc($wavePen, 142, 96, 38, 64, -62, 124)
$graphics.DrawArc($wavePen, 154, 76, 66, 104, -55, 110)

$master.Save((Join-Path $assets "agent-voice-notify-256.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$master.Save((Join-Path $web "icon.png"), [System.Drawing.Imaging.ImageFormat]::Png)

$sizes = @(16, 24, 32, 48, 64, 128, 256)
$frames = New-Object System.Collections.ArrayList

foreach ($size in $sizes) {
    $bitmap = New-Object System.Drawing.Bitmap($size, $size, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $small = [System.Drawing.Graphics]::FromImage($bitmap)
    $small.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
    $small.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
    $small.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::HighQuality
    $small.DrawImage($master, 0, 0, $size, $size)

    $stream = New-Object System.IO.MemoryStream
    $bitmap.Save($stream, [System.Drawing.Imaging.ImageFormat]::Png)
    [void]$frames.Add([pscustomobject]@{
        Size   = $size
        Bytes  = $stream.ToArray()
    })

    if ($size -eq 32) {
        $bitmap.Save((Join-Path $web "favicon.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    }

    $stream.Dispose()
    $small.Dispose()
    $bitmap.Dispose()
}

$icoPath = Join-Path $assets "agent-voice-notify.ico"
$file = [System.IO.File]::Create($icoPath)
$writer = New-Object System.IO.BinaryWriter($file)
$writer.Write([UInt16]0)
$writer.Write([UInt16]1)
$writer.Write([UInt16]$frames.Count)

$offset = 6 + (16 * $frames.Count)
foreach ($frame in $frames) {
    $dimension = if ($frame.Size -ge 256) { 0 } else { $frame.Size }
    $writer.Write([Byte]$dimension)
    $writer.Write([Byte]$dimension)
    $writer.Write([Byte]0)
    $writer.Write([Byte]0)
    $writer.Write([UInt16]1)
    $writer.Write([UInt16]32)
    $writer.Write([UInt32]$frame.Bytes.Length)
    $writer.Write([UInt32]$offset)
    $offset += $frame.Bytes.Length
}

foreach ($frame in $frames) {
    $writer.Write($frame.Bytes)
}

$writer.Close()
$file.Close()

$graphics.Dispose()
$master.Dispose()
$wavePen.Dispose()
$body.Dispose()
$border.Dispose()
$background.Dispose()

Write-Host "built $icoPath"
