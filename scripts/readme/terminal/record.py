#!/usr/bin/env python3
"""Records what a program shows on a terminal of a given size, piece by piece with the time of each:

    python3 record.py 120 36 wide.json -- bash install.sh

The film is cut from two such recordings of a real installation, on a new server: 120 x 36 and 46 x 34
(console.mjs says how)."""
import codecs, fcntl, json, os, pty, select, struct, sys, termios, time

cols, rows, out = int(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
command = sys.argv[sys.argv.index("--") + 1:]
pid, fd = pty.fork()
if pid == 0:
    time.sleep(0.2)  # until the terminal has its size
    os.environ["TERM"] = "xterm-256color"
    os.execvp(command[0], command)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
start, pieces, decode = time.time(), [], codecs.getincrementaldecoder("utf-8")("replace").decode
while True:
    if not select.select([fd], [], [], 0.05)[0]:
        continue
    try:
        data = os.read(fd, 65536)
    except OSError:  # the program has ended
        break
    if not data:
        break
    pieces.append([round(time.time() - start, 3), decode(data)])
    for _ in range(data.count(b"\x1b[5n")):  # "are you there?": a terminal nearby says yes at once
        os.write(fd, b"\x1b[0n")
code = os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1])
with open(out, "w") as f:
    json.dump({"cols": cols, "rows": rows, "code": code, "rec": pieces}, f)
print(f"exit {code} after {pieces[-1][0]:.1f} s")
