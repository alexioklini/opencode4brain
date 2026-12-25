// What »Als PDF« on the Mac makes of a page, as pictures: drucken <page.html> <out prefix>
// (WebKit's print operation as in setup/window_darwin.go, drawn with Apple's own PDF renderer –
// others draw gradients and grids differently). Used by bilder.mjs.
import Cocoa
import PDFKit
import WebKit
let a = CommandLine.arguments, pdf = URL(fileURLWithPath: a[2] + ".pdf")
func pictures() {
  let d = PDFDocument(url: pdf)!, k: CGFloat = 2
  for i in 0..<d.pageCount {
    let p = d.page(at: i)!, b = p.bounds(for: .mediaBox)
    let r = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(b.width * k), pixelsHigh: Int(b.height * k), bitsPerSample: 8, samplesPerPixel: 4,
      hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    let g = NSGraphicsContext(bitmapImageRep: r)!
    g.cgContext.setFillColor(.white); g.cgContext.fill(CGRect(x: 0, y: 0, width: b.width * k, height: b.height * k)); g.cgContext.scaleBy(x: k, y: k)
    p.draw(with: .mediaBox, to: g.cgContext); g.flushGraphics()
    try! r.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: a[2] + "-\(i + 1).png"))
  }
}
class Printer: NSObject, WKNavigationDelegate {
  var w: NSWindow!
  func webView(_ v: WKWebView, didFinish n: WKNavigation!) {
    DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
      let i = NSPrintInfo(); i.paperSize = NSSize(width: 595, height: 842); i.jobDisposition = .save
      i.topMargin = 36; i.bottomMargin = 36; i.leftMargin = 36; i.rightMargin = 36
      i.dictionary()[NSPrintInfo.AttributeKey.jobSavingURL] = pdf
      i.horizontalPagination = .fit; i.verticalPagination = .automatic; i.isVerticallyCentered = false
      let o = v.printOperation(with: i); o.showsPrintPanel = false; o.showsProgressPanel = false
      o.view?.frame = v.bounds
      o.runModal(for: self.w, delegate: self, didRun: #selector(self.done(_:ok:ctx:)), contextInfo: nil)
    }
  }
  @objc func done(_ o: NSPrintOperation, ok: Bool, ctx: UnsafeMutableRawPointer?) { if ok { pictures() }; exit(ok ? 0 : 1) }
}
let app = NSApplication.shared; app.setActivationPolicy(.prohibited)
let d = Printer(), v = WKWebView(frame: NSRect(x: 0, y: 0, width: 1000, height: 800))
d.w = NSWindow(contentRect: v.frame, styleMask: [.borderless], backing: .buffered, defer: false); d.w.contentView = v
v.navigationDelegate = d
let u = URL(fileURLWithPath: a[1]); v.loadFileURL(u, allowingReadAccessTo: u.deletingLastPathComponent())
app.run()
