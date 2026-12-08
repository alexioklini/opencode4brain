// brain-erkennen: Apple's on-device recognition for the translations of Brain-Agent (macOS 26+).
// A short-lived program: it loads what it needs, prints JSON on stdout and ends; nothing stays in memory.
//
//   brain-erkennen bild <image>              text lines of an image (Vision, VNRecognizeTextRequest)
//   brain-erkennen audio <file> [locale]     speech to text with times (SpeechAnalyzer / SpeechTranscriber)
//   brain-erkennen live [locale]             16 kHz mono PCM on stdin → text while recording (JSON lines)
//   brain-erkennen vorbereiten <locale>      puts the speech model of a language on the Mac in advance
//   brain-erkennen sprachen                  locales SpeechTranscriber offers and those installed
//
// Progress of `audio` goes to stderr as "fortschritt <seconds done> <seconds total>".
// Built by uebersetzungen/build.mjs: swiftc -O -parse-as-library -o brain-erkennen brain-erkennen.swift
import AVFoundation
import Foundation
import Speech
import Vision

func emit(_ value: Any) {
    let data = try! JSONSerialization.data(withJSONObject: value, options: [])
    FileHandle.standardOutput.write(data)
    FileHandle.standardOutput.write("\n".data(using: .utf8)!)
}

func fail(_ message: String) -> Never {
    emit(["ok": false, "error": message])
    exit(1)
}

func image(_ path: String) {
    let url = URL(fileURLWithPath: path)
    let request = VNRecognizeTextRequest()
    request.recognitionLevel = .accurate
    request.usesLanguageCorrection = true
    request.recognitionLanguages = ["de-DE", "en-US", "fr-FR", "it-IT", "es-ES", "pt-BR", "nl-NL", "pl-PL", "uk-UA", "ru-RU", "tr-TR"]
    request.automaticallyDetectsLanguage = true
    let handler = VNImageRequestHandler(url: url, options: [:])
    do {
        try handler.perform([request])
    } catch {
        FileHandle.standardError.write(("Vision: \(error)\n").data(using: .utf8)!)
        fail("Das Bild lässt sich nicht lesen.")
    }
    var lines: [[String: Any]] = []
    for observation in request.results ?? [] {
        guard let best = observation.topCandidates(1).first else { continue }
        let box = observation.boundingBox  // 0..1, origin bottom left
        lines.append(["text": best.string, "conf": Double(best.confidence),
                      "x": Double(box.minX), "y": Double(1 - box.maxY), "w": Double(box.width), "h": Double(box.height)])
    }
    var size: [String: Int] = [:]
    if let source = CGImageSourceCreateWithURL(url as CFURL, nil),
       let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any] {
        size["width"] = props[kCGImagePropertyPixelWidth] as? Int ?? 0
        size["height"] = props[kCGImagePropertyPixelHeight] as? Int ?? 0
    }
    emit(["ok": true, "engine": "vision", "width": size["width"] ?? 0, "height": size["height"] ?? 0, "lines": lines])
}

func audio(_ path: String, _ localeID: String) async {
    let locale = Locale(identifier: localeID)
    let supported = await SpeechTranscriber.supportedLocales
    guard supported.contains(where: { $0.identifier(.bcp47) == locale.identifier(.bcp47) }) else {
        fail("Diese Sprache erkennt der Mac nicht.")
    }
    let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange])
    do {
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            FileHandle.standardError.write("laden\n".data(using: .utf8)!)
            try await request.downloadAndInstall()
        }
        let file = try AVAudioFile(forReading: URL(fileURLWithPath: path))
        let total = Double(file.length) / file.processingFormat.sampleRate
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        let collect = Task { () -> [[String: Any]] in
            var segments: [[String: Any]] = []
            for try await result in transcriber.results {
                let text = String(result.text.characters).trimmingCharacters(in: .whitespaces)
                if text.isEmpty { continue }
                let start = result.range.start.seconds, end = result.range.end.seconds
                segments.append(["start": start.isFinite ? start : 0, "end": end.isFinite ? end : 0, "text": text])
                FileHandle.standardError.write(String(format: "fortschritt %.1f %.1f\n", end.isFinite ? end : 0, total).data(using: .utf8)!)
            }
            return segments
        }
        if let last = try await analyzer.analyzeSequence(from: file) {
            try await analyzer.finalizeAndFinish(through: last)
        } else {
            await analyzer.cancelAndFinishNow()
        }
        let segments = try await collect.value
        emit(["ok": true, "engine": "apple", "language": localeID, "duration": total, "segments": segments,
              "text": segments.map { $0["text"] as! String }.joined(separator: " ")])
    } catch {
        fail("Die Aufnahme lässt sich nicht in Text umwandeln.")
    }
}

func line(_ value: [String: Any]) {
    emit(value)
}

// live: 16 kHz mono 16-bit PCM on stdin while it is recorded; text comes as it is recognised,
// "vorlaeufig" first, then final ("text"); stdin closed = the end. Same lines as ue_sprache.py.
func live(_ localeID: String) async {
    let locale = Locale(identifier: localeID)
    let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [.volatileResults, .fastResults],
                                        attributeOptions: [.audioTimeRange])
    do {
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await request.downloadAndInstall()
        }
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else {
            fail("Diese Sprache erkennt der Mac nicht.")
        }
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        let (inputs, builder) = AsyncStream<AnalyzerInput>.makeStream()
        let source = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16000, channels: 1, interleaved: true)!
        let converter = AVAudioConverter(from: source, to: format)!
        try await analyzer.start(inputSequence: inputs)
        line(["event": "bereit", "laden_s": 0])
        let results = Task { () -> [[String: Any]] in
            var done: [[String: Any]] = []
            for try await result in transcriber.results {
                let text = String(result.text.characters).trimmingCharacters(in: .whitespaces)
                if text.isEmpty { continue }
                let start = result.range.start.seconds, end = result.range.end.seconds
                let seg: [String: Any] = ["start": start.isFinite ? start : 0, "end": end.isFinite ? end : 0, "text": text]
                if result.isFinal {
                    done.append(seg)
                    line(["event": "text", "segments": [seg]])
                } else {
                    line(["event": "vorlaeufig", "segments": [seg]])
                }
            }
            return done
        }
        let input = FileHandle.standardInput
        while true {
            let data = input.readData(ofLength: 16000)  // half a second
            if data.isEmpty { break }
            let frames = AVAudioFrameCount(data.count / 2)
            guard let buffer = AVAudioPCMBuffer(pcmFormat: source, frameCapacity: frames) else { continue }
            buffer.frameLength = frames
            data.withUnsafeBytes { raw in
                memcpy(buffer.int16ChannelData![0], raw.baseAddress!, Int(frames) * 2)
            }
            let capacity = AVAudioFrameCount(Double(frames) * format.sampleRate / 16000) + 16
            guard let converted = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { continue }
            var given = false
            var error: NSError?
            converter.convert(to: converted, error: &error) { _, status in
                if given { status.pointee = .noDataNow; return nil }
                given = true
                status.pointee = .haveData
                return buffer
            }
            if converted.frameLength > 0 { builder.yield(AnalyzerInput(buffer: converted)) }
        }
        builder.finish()
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        let done = try await results.value
        line(["event": "fertig", "segments": done, "text": done.map { $0["text"] as! String }.joined(separator: " "), "sprache": localeID])
    } catch {
        line(["event": "fehler", "error": "Die Aufnahme lässt sich nicht in Text umwandeln."])
        exit(1)
    }
}

// vorbereiten: the speech model of a language is put on the Mac now (setup), not at the first recording.
func prepare(_ localeID: String) async {
    let transcriber = SpeechTranscriber(locale: Locale(identifier: localeID), transcriptionOptions: [], reportingOptions: [], attributeOptions: [])
    do {
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await request.downloadAndInstall()
        }
        emit(["ok": true, "language": localeID])
    } catch {
        fail("Das Sprachmodell für \(localeID) ließ sich nicht laden.")
    }
}

func languages() async {
    let supported = await SpeechTranscriber.supportedLocales.map { $0.identifier(.bcp47) }
    let installed = await SpeechTranscriber.installedLocales.map { $0.identifier(.bcp47) }
    emit(["ok": true, "supported": supported.sorted(), "installed": installed.sorted()])
}

@main
struct Main {
    static func main() async {
        let args = CommandLine.arguments
        switch (args.count, args.count > 1 ? args[1] : "") {
        case (3, "bild"): image(args[2])
        case (3, "audio"): await audio(args[2], "de-DE")
        case (4, "audio"): await audio(args[2], args[3])
        case (2, "sprachen"): await languages()
        case (2, "live"): await live("de-DE")
        case (3, "live"): await live(args[2])
        case (3, "vorbereiten"): await prepare(args[2])
        default: fail("Aufruf: brain-erkennen bild <Bild> | audio <Datei> [Sprache] | sprachen")
        }
    }
}
