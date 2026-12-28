// Run `swift brand/export.swift` from the repository root on macOS.
// Only needed when the artwork changes. Normal builds use the checked-in exports.
import AppKit

let root = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
let iconset = root.appendingPathComponent("build/AfterF12.iconset")
try FileManager.default.createDirectory(at: iconset, withIntermediateDirectories: true)

func artwork(_ name: String) throws -> String {
    let svg = try String(contentsOf: root.appendingPathComponent("brand/\(name).svg"), encoding: .utf8)
    guard let start = svg.range(of: "</title>"), let end = svg.range(of: "</svg>") else {
        fatalError("Missing title or closing tag in \(name).svg")
    }
    return String(svg[start.upperBound..<end.lowerBound])
}

let mark = try artwork("mark")
let type = try artwork("wordmark")
let graphite = "#141414"

func svg(_ width: Int, _ height: Int, _ content: String) -> String {
    """
    <svg xmlns="http://www.w3.org/2000/svg" width="\(width)" height="\(height)" viewBox="0 0 \(width) \(height)" role="img" aria-label="AfterF12">
    \(content)
    </svg>

    """
}

func png(_ svg: String, size: Int, height: Int? = nil, to url: URL) throws {
    let h = height ?? size
    guard let image = NSImage(data: Data(svg.utf8)),
          let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: h,
              bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
              colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0),
          let context = NSGraphicsContext(bitmapImageRep: bitmap) else {
        fatalError("Cannot render \(url.lastPathComponent)")
    }
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    image.draw(in: NSRect(x: 0, y: 0, width: size, height: h))
    NSGraphicsContext.restoreGraphicsState()
    try bitmap.representation(using: .png, properties: [:])!.write(to: url)
}

let header = svg(680, 192, """
<rect width="680" height="192" rx="22" fill="\(graphite)"/>
<g transform="translate(28 32) scale(.5)">\(mark)</g>
<g transform="translate(168 49) scale(1.05)">\(type)</g>
""")
try header.write(to: root.appendingPathComponent("brand/lockup.svg"), atomically: true, encoding: .utf8)

// Continue the function row with a custom key, then mic, command and mixer.
// Outlined legends keep the export independent of installed fonts.
let f1 = "M31 82V50H49M31 65H46M58 56L66 50V82"
let legends = [
    f1 + "M80 60a10 10 0 0 1 20 0v12a10 10 0 0 1 -20 0Z",
    f1 + "M84 56L92 50V82",
    f1 + "M80 59C80 46 100 46 100 59Q100 64 94 69L80 82H100",
    "",
    "M56 53a10 10 0 0 1 20 0V67a10 10 0 0 1 -20 0ZM46 65a20 20 0 0 0 40 0M66 85V94M57 94H75",
    "M44 50L60 66L44 82M67 82H89",
    "M43 54H52M68 54H89M43 78H66M82 78H89M52 54a8 8 0 1 0 16 0a8 8 0 1 0 -16 0M66 78a8 8 0 1 0 16 0a8 8 0 1 0 -16 0"
]
let row = legends.enumerated().map { i, path in
    let key = path.isEmpty
    let face = key ? "#CAFA47" : "#252525"
    let base = key ? "#79992A" : "#393939"
    let ink = i < 3 ? "#ADADA9" : "#F4F4F2"
    let glyph = key
        ? "<g transform=\"translate(20 20) scale(.36)\">\(mark.replacingOccurrences(of: face, with: graphite))</g>"
        : "<path d=\"\(path)\" fill=\"none\" stroke=\"\(ink)\" stroke-width=\"5\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/>"
    return """
    <g transform="translate(\(112 + i * 154) 360)">
      <rect width="132" height="144" rx="24" fill="\(base)"/>
      <rect x="1" y="1" width="130" height="132" rx="23" fill="\(face)" stroke="\(base)" stroke-width="2"/>
      \(glyph)
    </g>
    """
}.joined()
let social = svg(1280, 640, """
<rect width="1280" height="640" fill="\(graphite)"/>
<g transform="translate(244 124) scale(1.8)">\(type)</g>
\(row)
""")
try png(social, size: 1280, height: 640, to: root.appendingPathComponent("brand/social.png"))

let tile = svg(256, 256, "<rect width=\"256\" height=\"256\" fill=\"\(graphite)\"/>\(mark)")
try png(tile, size: 180, to: root.appendingPathComponent("web/shared/icon.png"))

let app = svg(256, 256, """
<rect x="24" y="24" width="208" height="208" rx="46" fill="\(graphite)"/>
<g transform="translate(24 24) scale(.8125)">\(mark)</g>
""")
for points in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let file = "icon_\(points)x\(points)\(scale == 2 ? "@2x" : "").png"
        try png(app, size: points * scale, to: iconset.appendingPathComponent(file))
    }
}
let tool = Process()
tool.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
tool.arguments = ["-c", "icns", iconset.path, "-o", "packaging/AppIcon.icns"]
try tool.run()
tool.waitUntilExit()
exit(tool.terminationStatus)
