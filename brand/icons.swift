// Run `swift brand/icons.swift` from the repository root on macOS, after a change
// of mark.svg. It draws the pictures of the installed app. They have 16 colours:
// AppKit writes only full-colour PNGs, which are too large for web/extra.
import AppKit

let root = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
let source = try String(contentsOf: root.appendingPathComponent("brand/mark.svg"), encoding: .utf8)
guard let start = source.range(of: "</title>"), let end = source.range(of: "</svg>") else {
    fatalError("Missing title or closing tag in mark.svg")
}
let mark = String(source[start.upperBound..<end.lowerBound])
let ground = [20, 20, 20], ink = [202, 250, 71] // #141414 and #CAFA47
let scale = 0.78 // keeps the mark in the circle that every shape of icon shows

// How much ink each pixel has, 0 to 15.
func draw(_ size: Int) -> [[UInt8]] {
    let edge = 256 * (1 - scale) / 2
    let svg = """
    <svg xmlns="http://www.w3.org/2000/svg" width="256" height="256" viewBox="0 0 256 256">
    <rect width="256" height="256" fill="#141414"/>
    <g transform="translate(\(edge) \(edge)) scale(\(scale))">\(mark)</g>
    </svg>
    """
    guard let image = NSImage(data: Data(svg.utf8)),
          let bitmap = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size,
              bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
              colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0),
          let context = NSGraphicsContext(bitmapImageRep: bitmap), let pixels = bitmap.bitmapData else {
        fatalError("Cannot draw")
    }
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    image.draw(in: NSRect(x: 0, y: 0, width: size, height: size))
    context.flushGraphics()
    NSGraphicsContext.restoreGraphicsState()
    return (0..<size).map { y in
        (0..<size).map { x in
            let green = Double(pixels[y * bitmap.bytesPerRow + x * 4 + 1])
            return UInt8(max(0, min(15, ((green - 20) / 230 * 15).rounded())))
        }
    }
}

func big(_ n: UInt32) -> [UInt8] { [24, 16, 8, 0].map { UInt8(n >> $0 & 255) } }

func crc(_ bytes: [UInt8]) -> UInt32 {
    ~bytes.reduce(UInt32.max) { sum, byte in
        (0..<8).reduce(sum ^ UInt32(byte)) { value, _ in value & 1 == 1 ? value >> 1 ^ 0xEDB8_8320 : value >> 1 }
    }
}

func chunk(_ name: String, _ data: [UInt8]) -> [UInt8] {
    let body = Array(name.utf8) + data
    return big(UInt32(data.count)) + body + big(crc(body))
}

func png(_ rows: [[UInt8]]) throws -> Data {
    // Each row: no filter, then two pixels in a byte.
    let raw: [UInt8] = rows.flatMap { (row: [UInt8]) -> [UInt8] in
        [0] + stride(from: 0, to: row.count, by: 2).map { row[$0] << 4 | row[$0 + 1] }
    }
    var a: UInt32 = 1, b: UInt32 = 0
    for byte in raw {
        a = (a + UInt32(byte)) % 65521
        b = (b + a) % 65521
    }
    let packed = [UInt8](try (Data(raw) as NSData).compressed(using: .zlib) as Data) // without head and sum
    let palette = (0..<16).flatMap { step in
        zip(ground, ink).map { UInt8($0 + (($1 - $0) * step + 7) / 15) }
    }
    let size = big(UInt32(rows.count))
    return Data([137, 80, 78, 71, 13, 10, 26, 10]
        + chunk("IHDR", size + size + [4, 3, 0, 0, 0])
        + chunk("PLTE", palette)
        + chunk("IDAT", [0x78, 0xDA] + packed + big(b << 16 | a))
        + chunk("IEND", []))
}

for size in [192, 512] {
    try png(draw(size)).write(to: root.appendingPathComponent("web/extra/icon-\(size).png"))
}
