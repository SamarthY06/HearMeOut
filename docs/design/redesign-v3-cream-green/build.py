#!/usr/bin/env python3
# Builds BOTH artifacts from the single source of truth (journeys-src.html):
#   journeys.html   -> the journey-flow view (horizontal rows, connectors)
#   frames-all.html -> the same frames as a flat wrapping gallery (always in sync)
# Run this after ANY edit to journeys-src.html so the two never drift.
import base64, os

here = os.path.dirname(os.path.abspath(__file__))
art = os.path.join(here, "art-cream-green") + "/"
uri = lambda p: "data:image/png;base64," + base64.b64encode(open(art + p, "rb").read()).decode()


def inject(h):
    return (h.replace("{{HERO}}", uri("hero-w.png"))
             .replace("{{AVA}}", uri("ava-w.png"))
             .replace("{{ARJUN}}", uri("arjun-w.png")))


src = open(os.path.join(here, "journeys-src.html")).read()

# 1. journeys.html
open(os.path.join(here, "journeys.html"), "w").write(inject(src))

# 2. frames-all.html: wrap the rows, hide the flow connectors, retitle
g = src
g = g.replace("<title>HearMeOut · user journeys (cream + green)</title>",
              "<title>HearMeOut · all frames (cream + green)</title>")
g = g.replace('<p class="eyebrow">User journeys · cream + green · chat-first</p>',
              '<p class="eyebrow">All frames · cream + green · in sync with the journeys</p>')
g = g.replace("<h1 class=\"serif\">Every use case, told as <em>journeys.</em></h1>",
              "<h1 class=\"serif\">Every frame, in one <em>gallery.</em></h1>")
g = g.replace("</style>",
              "\n  /* gallery overrides: wrap the frames, drop the flow arrows */\n"
              "  .jrow{flex-wrap:wrap!important;overflow:visible!important;gap:16px 14px!important}\n"
              "  .arrow,.branch{display:none!important}\n"
              "</style>", 1)
open(os.path.join(here, "frames-all.html"), "w").write(inject(g))

print("built journeys.html + frames-all.html; em-dash count (must be 0):",
      inject(src).count("—") + inject(g).count("—"))
