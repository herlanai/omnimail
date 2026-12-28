# OmniMail 应用图标与首页插图

## 应用图标

应用使用 OmniMail 0.2.0 的象牙白开口信封与蓝色星光图标。[透明底 1024 × 1024 PNG](../assets/app-icon.png) 来自该版本的 AppIcon.icns，主窗口和独立阅读窗口在 Dock 中都使用这张图。运行 `pnpm icon` 会通过 macOS 的 `sips` 从原图生成[128 × 128 标志](../assets/mark.png)，供侧栏、浏览器标签、Google 登录结果页和安装窗口使用。

[打包脚本](../scripts/package.sh) 使用 `sips` 生成各尺寸的标准和高清图标，再用 `iconutil` 合成为 `OmniMail.app/Contents/Resources/AppIcon.icns`。Finder 中的应用和 DMG 卷共用这份 ICNS。

## 首页装饰插图

对话首页的[瓷质信封插图](../public/envelope.webp) 使用内置 imagegen 工具生成，页面使用 480 × 480 的透明底 WebP。

### 插图原始提示词

Use case: stylized-concept. Asset type: a premium 3D miniature for the empty chat state of a minimalist Chinese macOS AI mail client, on a transparent background. Render a single open porcelain envelope with a letter slipping out, floating playfully at a slight counterclockwise tilt, bottom edge angled UP toward the right, near-frontal subtle 3/4 view. Broad warm milk-white ivory ceramic envelope, neatly constructed V folds, softly rounded beveled thick edges and softly raised seams, clay, satin ceramic. Behind it a visible pale powder blue inner lining of the back flap and a white letter with two short pill-shaped pale blue-grey embossed lines. Next to the upper right of the letter floats a gorgeous plump four-point sparkle in glazed periwinkle sky blue like a tiny sculpted ceramic star, and a second much smaller blue sparkle above it. One small lustrous ivory four point glint at left. Airy, delightful, elegant, tactile and simple with strong silhouette, like an Apple-quality product render. Very soft broad light from the upper left, realistic soft ambient occlusion inside the folds, tiny beautiful edge highlights, warm gray dimensional shadows. Center the group in a square frame with an even narrow safe margin around it. Isolated transparent alpha cutout only. No ground, no backdrop, no cast shadow on the ground, no platform, no container tile, no lettering, no branding, no watermark, no other objects, no faces, no outlines.
