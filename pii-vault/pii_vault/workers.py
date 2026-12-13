"""Detection in processes of their own.

The language models are the one part of the service that needs a processor for seconds at a
time, and threads of one Python process share a processor for most of that work. Each worker
process loads the models itself and searches the pieces of text it is handed, on a few threads;
the main process keeps the vault, the database and the caches and loads no model at all.

Processes are started with "spawn" on every platform (Windows knows nothing else): nothing is
inherited, and all that travels are texts in and findings out – and with each text the settings
of the types (which are found, normalize.current()): the web GUI changes them in the main process
only, and every piece is searched with the settings of the request it belongs to. Each process has a
pipe of its own: one that dies takes nothing with it but the pieces it was working on, and those are given
to another.
"""
from __future__ import annotations

import multiprocessing
import threading


STRUCTURE = "structure:"   # a task whose mode starts like this asks for the tables of the text


def _work(pipe, threads: int) -> None:
    """A worker process: loads the models, then searches pieces on `threads` threads."""
    from . import normalize as nz
    from .detect import Detector
    try:
        detector = Detector()
    except BaseException as error:  # noqa: BLE001 - the main process must hear of it
        pipe.send((None, None, f"{type(error).__name__}: {error}"))
        return
    pipe.send((None, None, None))   # ready
    reading, writing = threading.Lock(), threading.Lock()

    def loop() -> None:
        while True:
            with reading:
                try:
                    task = pipe.recv()
                except (EOFError, OSError):
                    return
            number, text, mode, types = task
            try:
                with nz.using(types):
                    answer = (number, search(text, mode), None)
            except BaseException as error:  # noqa: BLE001
                answer = (number, None, f"{type(error).__name__}: {error}")
            with writing:
                try:
                    pipe.send(answer)
                except (BrokenPipeError, OSError):
                    return

    def search(text, mode):
        if mode.startswith(STRUCTURE):
            # The tables of a text (structured.analyze): the plan travels back as it is.
            from . import structured
            _, how, strict = mode.split(":")
            return structured.analyze(text, detector, how, strict == "1")
        return [(f.entity_type, f.text, f.score, f.context) for f in detector._piece(text, mode, None)]

    pool = [threading.Thread(target=loop, daemon=True) for _ in range(max(1, threads) - 1)]
    for thread in pool:
        thread.start()
    loop()


class _Worker:
    def __init__(self, owner: "Workers"):
        self.owner = owner
        self.pipe, far = owner.context.Pipe()
        self.process = owner.context.Process(target=_work, args=(far, owner.threads), name="pii-detect", daemon=True)
        self.process.start()
        far.close()
        self.sending = threading.Lock()
        self.busy: dict[int, list] = {}      # number -> entry [event, findings, error, text, mode, tries, types]
        self.ready = threading.Event()
        self.failed: str | None = None
        self.alive = True
        threading.Thread(target=self._collect, name="pii-worker", daemon=True).start()

    def _collect(self) -> None:
        try:
            while True:
                number, found, error = self.pipe.recv()
                if number is None:
                    self.failed = error
                    self.ready.set()
                    if error:
                        break
                    continue
                with self.owner.lock:
                    entry = self.busy.pop(number, None)
                if entry is not None:
                    entry[1], entry[2] = found, error
                    entry[0].set()
        except (EOFError, OSError):
            pass
        self.owner._lost(self)


class Workers:
    """`processes` worker processes with `threads` threads each; `piece` searches one piece of text."""

    def __init__(self, processes: int, threads: int, start_timeout: float = 300.0, timeout: float = 600.0):
        self.threads = max(1, int(threads))
        self.timeout = timeout
        self.context = multiprocessing.get_context("spawn")
        self.lock = threading.Lock()
        self.number = 0
        self.closed = False
        self.workers = [_Worker(self) for _ in range(max(1, int(processes)))]
        for worker in self.workers:
            if not worker.ready.wait(start_timeout) or worker.failed:
                self.close()
                raise RuntimeError("Die Erkennungsprozesse sind nicht gestartet: " + (worker.failed or "Zeitüberschreitung"))

    @property
    def slots(self) -> int:
        return len(self.workers) * self.threads

    @property
    def processes(self) -> list:
        return [worker.process for worker in self.workers]

    def _lost(self, worker: _Worker) -> None:
        """A worker process is gone: another takes its place, and what it was working on is handed on."""
        with self.lock:
            worker.alive = False
            orphans = list(worker.busy.values())
            worker.busy.clear()
            if self.closed:
                for entry in orphans:
                    entry[2] = "der Dienst wird beendet"
                    entry[0].set()
                return
            if worker in self.workers:
                self.workers[self.workers.index(worker)] = _Worker(self)
        for entry in orphans:
            entry[5] += 1
            if entry[5] > 2:
                entry[2] = "ein Erkennungsprozess ist wiederholt ausgefallen"
                entry[0].set()
            else:
                self._hand(entry)

    def _hand(self, entry: list) -> None:
        with self.lock:
            self.number += 1
            number = self.number
            # To the process with the least to do; one that is still loading its models comes last.
            worker = min((w for w in self.workers if w.alive), key=lambda w: (not w.ready.is_set(), len(w.busy)))
            worker.busy[number] = entry
        try:
            with worker.sending:
                worker.pipe.send((number, entry[3], entry[4], entry[6]))
        except (BrokenPipeError, OSError):
            pass   # its reader notices and hands the piece on

    def piece(self, text: str, mode: str, types=None) -> list[tuple]:
        """`types`: the settings of the types to search with (normalize.current()); None: those of
        this process at this moment."""
        if types is None:
            from . import normalize as nz
            types = nz.current()
        entry = [threading.Event(), None, None, text, mode, 0, types]
        self._hand(entry)
        if not entry[0].wait(self.timeout):
            raise RuntimeError("Ein Erkennungsprozess hat nicht geantwortet")
        if entry[2]:
            raise RuntimeError("Erkennung gescheitert: " + entry[2])
        return entry[1]

    def structure(self, text: str, mode: str, strict: bool, types=None):
        """structured.analyze(text, detector, mode, strict), run in a worker process."""
        return self.piece(text, f"{STRUCTURE}{mode}:{int(bool(strict))}", types)

    def close(self) -> None:
        with self.lock:
            self.closed = True
            workers = list(self.workers)
        for worker in workers:
            try:
                worker.pipe.close()
            except OSError:
                pass
            worker.process.join(timeout=2)
            if worker.process.is_alive():
                worker.process.terminate()
