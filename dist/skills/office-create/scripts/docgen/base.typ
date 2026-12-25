// Building blocks of the PDF. The lines above this text (colours `c`, `meta`, `words`) are written by pdf_out.py.
#set document(title: meta.title, author: meta.author)
#set text(font: meta.font, size: 10pt, fill: c.ink, lang: meta.lang)
#set par(leading: 0.78em, spacing: 1.1em)

#let wordmark(col: white) = {
  if meta.logo != none and col != white {
    image(meta.logo, height: 20pt)
  } else if meta.org != "" {
    grid(columns: (auto, auto), column-gutter: 8pt, align: horizon,
      if meta.orgicon != none { image(meta.orgicon, width: 24pt) },
      text(10pt, weight: "bold", fill: col, tracking: 1.6pt, upper(meta.org)))
  }
}

#let cover() = page(margin: 0pt, fill: c.primary, header: none, footer: none)[
  #place(top + left, image(meta.cover, width: 100%, height: 100%))
  #place(top + left, dx: 2.4cm, dy: 2.2cm, wordmark())
  #place(left + horizon, dx: 2.4cm, dy: 2.2cm, block(width: 16.2cm)[
    #if meta.kicker != "" [#text(10pt, weight: "semibold", fill: c.highlight, tracking: 2.4pt, upper(meta.kicker)) #v(10pt)]
    #block(width: meta.titlewidth, text(meta.titlesize, weight: "bold", fill: white)[#set par(leading: 0.5em); #meta.title])
    #v(10pt)
    #rect(width: 56pt, height: 4pt, radius: 2pt, fill: c.accent)
    #v(12pt)
    #block(width: 12cm, text(13.5pt, fill: c.soft)[#set par(leading: 0.8em); #meta.subtitle])
  ])
  #place(bottom + left, dx: 2.4cm, dy: -2.2cm, grid(
    columns: meta.facts.len() * (auto,), column-gutter: 28pt,
    ..meta.facts.map(p => [
      #text(7.5pt, fill: c.soft2, tracking: 1.2pt, weight: "semibold", upper(p.at(0))) \
      #text(10pt, fill: white, weight: "medium", p.at(1))
    ])
  ))
]

#let inner(body) = {
  set page(
    paper: "a4", margin: (x: 2.2cm, top: 2.9cm, bottom: 2.3cm),
    header: [
      #grid(columns: (1fr, auto), align: horizon, wordmark(col: c.primary), text(8pt, fill: c.muted, meta.title))
      #v(-4pt)
      #line(length: 100%, stroke: 0.6pt + c.line)
    ],
    footer: context [
      #line(length: 100%, stroke: 0.6pt + c.line)
      #v(-3pt)
      #grid(columns: (1fr, auto), align: horizon,
        text(7.5pt, fill: c.muted, meta.footer),
        box(fill: c.primary, radius: 9pt, inset: (x: 8pt, y: 4pt), text(8pt, fill: white, weight: "bold", counter(page).display())))
    ],
  )
  body
}

// A chapter starts a new page only when the current one is more than half full.
// The decision looks at a mark that ends the chapter before, whose place does not depend on the decision.
#let chapter-gap(n) = {
  block(height: 0pt, above: 0pt, below: 0pt)[#metadata(none)#label("chapter-end-" + str(n))]
  context {
    let end = query(label("chapter-end-" + str(n))).first().location().position()
    if end.y > 0.52 * page.height { pagebreak(weak: true) } else { v(30pt) }
  }
}

#let chapter(num, title) = block(breakable: false, sticky: true)[
  #if num != "" [#text(8.5pt, weight: "bold", fill: c.accent, tracking: 2pt, upper(words.chapter) + " " + num) #v(-5pt)]
  #text(25pt, weight: "bold", fill: c.primary)[#set par(leading: 0.5em); #title]
  #v(-7pt)
  #rect(width: 40pt, height: 3.5pt, radius: 2pt, fill: c.highlight)
  #v(2pt)
]

#let h2(title) = block(above: 20pt, below: 10pt, sticky: true, text(13pt, weight: "bold", fill: c.primary, title))
#let lead(body) = block(below: 14pt, text(11.5pt, fill: c.muted)[#set par(leading: 0.8em); #body])
#let para(body) = block(below: 10pt, body)

#let bullets(items, ordered: false) = block(below: 10pt, {
  for (i, it) in items.enumerate() {
    grid(columns: (16pt, 1fr), row-gutter: 0pt,
      if ordered { text(weight: "bold", fill: c.accent, str(i + 1) + ".") } else { pad(top: 3.5pt, circle(radius: 2.4pt, fill: c.accent)) },
      it)
    v(-4pt)
  }
})

// Cards of one row share the height of the tallest.
#let row-of-cards(items, card) = block(breakable: false, below: 14pt, layout(size => {
  let gutter = 10pt
  let w = (size.width - gutter * (items.len() - 1)) / items.len()
  let h = calc.max(..items.map(k => measure(card(k, w, auto)).height))
  grid(columns: items.len() * (w,), column-gutter: gutter, ..items.map(k => card(k, w, h)))
}))

#let kpis(items) = row-of-cards(items, (k, w, tall) => box(width: w, height: tall, inset: 12pt, radius: 13pt, fill: white, stroke: 0.8pt + c.line)[
    #grid(columns: (auto, 1fr), align: (left + horizon, right + horizon),
      if k.icon != none { image(k.icon, width: 29pt) },
      if k.delta != "" { box(fill: c.accentl, radius: 8pt, inset: (x: 6pt, y: 3pt), text(7.5pt, weight: "bold", fill: c.accentd, k.delta)) })
    #v(5pt)
    #text(if k.value.len() + k.unit.len() > 9 { 18pt } else { 25pt }, weight: "bold", fill: c.primary, k.value)#h(2pt)#text(if k.unit.len() > 5 { 9pt } else { 11pt }, weight: "semibold", fill: c.muted, k.unit)
    #v(-3pt)
    #text(8.5pt, fill: c.muted, k.label)
  ])

#let cards(items) = row-of-cards(items, (k, w, tall) => box(width: w, height: tall, inset: 13pt, radius: 13pt, stroke: 0.8pt + c.line)[
    #if k.icon != none [#image(k.icon, width: 29pt) #v(3pt)]
    #text(11pt, weight: "bold", fill: c.primary, k.title)
    #v(-5pt)
    #text(9pt, fill: c.muted, k.body)
    #if k.value != "" [
      #v(1pt)
      #line(length: 100%, stroke: 0.6pt + c.line)
      #v(-3pt)
      #text(15pt, weight: "bold", fill: c.accent, k.value)
    ]
  ])

#let timeline(items) = block(breakable: false, below: 14pt, grid(
  columns: items.len() * (1fr,), column-gutter: 0pt,
  ..items.map(s => [
    #grid(columns: (auto, 1fr), align: horizon,
      circle(radius: 8pt, fill: if s.done { c.accent } else { white }, stroke: 2pt + c.accent,
        align(center + horizon, if s.done { text(8pt, weight: "bold", fill: white, sym.checkmark) })),
      line(length: 100%, stroke: (paint: if s.done { c.accent } else { c.line }, thickness: 2pt)))
    #v(2pt)
    #text(8pt, weight: "bold", fill: c.accent, tracking: 1.2pt, upper(s.when)) \
    #text(11pt, weight: "bold", fill: c.primary, s.title)
    #v(-5pt)
    #pad(right: 10pt, text(9pt, fill: c.muted, s.body))
  ])
))

#let steps(items) = block(below: 12pt, {
  for (i, s) in items.enumerate() {
    block(breakable: false, above: 0pt, below: 0pt, inset: (y: 6pt), stroke: (bottom: 0.5pt + c.line), width: 100%,
      grid(columns: (auto, 1fr, auto), column-gutter: 10pt, align: horizon,
        box(width: 18pt, height: 18pt, radius: 50%, fill: c.accentl, align(center + horizon, text(9pt, weight: "bold", fill: c.accentd, str(i + 1)))),
        text(10pt, s.body),
        text(8.5pt, fill: c.muted, s.when)))
  }
})

#let callout(icon, fill, title, body) = block(width: 100%, fill: fill, radius: 13pt, inset: 13pt, breakable: false, below: 14pt,
  grid(columns: (auto, 1fr), column-gutter: 11pt,
    image(icon, width: 29pt),
    [#if title != "" [#text(10.5pt, weight: "bold", fill: c.primary, title) \ ]#text(9.5pt, body)]))

#let quote-block(body, source) = block(breakable: false, above: 16pt, below: 16pt, grid(
  columns: (auto, 1fr), column-gutter: 14pt,
  box(height: 34pt, align(top, text(64pt, weight: "bold", fill: c.accent, "“"))),
  [
    #text(14pt, weight: "medium", fill: c.primary, style: "italic")[#set par(leading: 0.8em); #body]
    #if source != "" [#v(-2pt) #text(9pt, fill: c.muted, source)]
  ]))

#let banner(icon, title, body, kicker) = block(width: 100%, fill: c.primary, radius: 11pt, inset: 18pt, clip: true, breakable: false, below: 14pt)[
  #place(top + right, dx: 60pt, dy: -70pt, circle(radius: 70pt, fill: c.primary2))
  #place(top + right, dx: 20pt, dy: -40pt, circle(radius: 30pt, fill: c.accent))
  #grid(columns: (auto, 1fr), column-gutter: 14pt, align: horizon,
    image(icon, width: 36pt),
    pad(right: 50pt)[
      #if kicker != "" [#text(8pt, weight: "bold", fill: c.highlight, tracking: 1.6pt, upper(kicker)) \ ]
      #text(15pt, weight: "bold", fill: white, title)
      #if body != "" [\ #text(9.5pt, fill: c.soft, body)]
    ])
]

#let chart(file, title, width: 100%) = block(stroke: 0.8pt + c.line, radius: 13pt, inset: 12pt, width: 100%, breakable: false, below: 14pt)[
  #if title != "" [#text(9pt, weight: "bold", fill: c.primary, title) #v(2pt)]
  #align(center, image(file, width: width))
]

#let picture(file, caption) = block(breakable: false, below: 14pt, width: 100%)[
  #block(radius: 13pt, clip: true, image(file, width: 100%))
  #if caption != "" [#v(-6pt) #text(8pt, fill: c.muted, caption)]
]

#let bar(v, col) = box(width: 62pt, height: 6pt, radius: 3pt, fill: c.line, clip: true, baseline: -1pt,
  align(left, rect(width: 62pt * v / 100, height: 6pt, fill: col)))
#let pill(body, fg, bg) = box(fill: bg, radius: 8pt, inset: (x: 7pt, y: 3pt), text(7.5pt, weight: "bold", fill: fg, body))

#let tbl(head, aligns, widths, cells) = block(radius: 13pt, clip: true, stroke: 0.8pt + c.line, width: 100%, below: 14pt,
  table(
    columns: widths, stroke: none, inset: (x: 10pt, y: 8pt), align: (x, y) => aligns.at(x) + horizon,
    fill: (x, y) => if y == 0 { c.primary } else if calc.even(y) { c.paper } else { white },
    table.header(..head.map(t => text(8.5pt, weight: "bold", fill: white, tracking: 0.4pt, t))),
    ..cells,
  ))

#let cols(widths, ..parts) = grid(columns: widths, column-gutter: 16pt, ..parts.pos())
