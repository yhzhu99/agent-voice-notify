param(
    [int]$Volume = 70,
    [int]$Rate = 0,
    [string]$Voice = "Microsoft Huihui Desktop"
)

$ErrorActionPreference = "Stop"
[Console]::InputEncoding = New-Object System.Text.UTF8Encoding $false
$text = [Console]::In.ReadToEnd()
if ([string]::IsNullOrWhiteSpace($text)) { exit 0 }

Add-Type -AssemblyName System.Speech
$synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
$synth.Volume = [Math]::Max(0, [Math]::Min(100, $Volume))
$synth.Rate = [Math]::Max(-10, [Math]::Min(10, $Rate))
if (-not [string]::IsNullOrWhiteSpace($Voice)) {
    try { $synth.SelectVoice($Voice) } catch { }
}
$synth.Speak($text)
$synth.Dispose()
