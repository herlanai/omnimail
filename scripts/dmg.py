# Loaded by dmgbuild. Coordinates correspond to the two wells in installer.html.
import os

app = os.path.abspath("build/OmniMail.app")
files = [app]
symlinks = {"Applications": "/Applications"}
icon = os.path.join(app, "Contents/Resources/AppIcon.icns")
background = defines["art"]
format = "UDZO"
window_rect = ((210, 140), (660, 466))
icon_locations = {"OmniMail.app": (166, 249), "Applications": (494, 249)}
icon_size = 104
text_size = 13
