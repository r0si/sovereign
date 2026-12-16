# README assets

Images referenced by [README.md](../../README.md) and [README.zh.md](../../README.zh.md).

| File | How it is produced |
|---|---|
| `screens/dashboard.png` | README dashboard capture: 1280×560 |
| `social-preview.png` | 1280×640 card composed from `screens/dashboard.png`; upload it manually under **Settings → Social preview** (GitHub has no API for this field) |

These are README captures of the Windows desktop console. Replace the files in
`screens/` when a seeded demo environment produces fresh screenshots, keeping
the same names so the READMEs do not change.

## Re-cropping the dashboard

```powershell
Add-Type -AssemblyName System.Drawing
$src = "docs/assets/screens/dashboard.png"
$img = [System.Drawing.Image]::FromFile((Resolve-Path $src))
$h = 560
$bmp = New-Object System.Drawing.Bitmap 1280, $h
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.DrawImage($img, (New-Object System.Drawing.Rectangle 0, 0, 1280, $h),
                  (New-Object System.Drawing.Rectangle 0, 0, 1280, $h),
                  [System.Drawing.GraphicsUnit]::Pixel)
$bmp.Save((Join-Path (Resolve-Path docs/assets/screens) "dashboard-cropped.png"),
          [System.Drawing.Imaging.ImageFormat]::Png)
$g.Dispose(); $bmp.Dispose(); $img.Dispose()
```

Keep the width at 1280 px: GitHub scales README images to the column width, so a
wider file only adds download weight.
