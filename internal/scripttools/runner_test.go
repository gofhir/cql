package scripttools

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// runner runs scripts/run-mutations.py over a directory of toy scripts.
func runner(t *testing.T, dir string, env ...string) (output string, code int) {
	t.Helper()
	return run(t, repoRoot, environment(env...), "python3", "-I", "scripts/run-mutations.py", dir)
}

func TestRunnerKeepsTheOrderOfBothStreams(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "echo one\necho two >&2\necho three\n")
	if out, _ := runner(t, dir); !strings.Contains(out, "one\ntwo\nthree") {
		t.Errorf("not in the order written:\n%s", out)
	}
}

// A path given twice runs once, and two scripts with one name do not share a
// directory.
func TestRunnerTellsScriptsByPath(t *testing.T) {
	first, second, log := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "log")
	for name, dir := range map[string]string{"first": first, "second": second} {
		write(t, filepath.Join(dir, "a.sh"), "echo "+name+" >>"+log+"\necho out of "+name+"\n")
	}
	same := filepath.Join(t.TempDir(), "same.sh")
	link(t, filepath.Join(first, "a.sh"), same)
	out, code := run(t, repoRoot, environment(), "python3", "-I", "scripts/run-mutations.py",
		first, filepath.Join(first, "a.sh"), first+"/./a.sh", same, second)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	ran := strings.Fields(read(t, log))
	slices.Sort(ran)
	if !slices.Equal(ran, []string{"first", "second"}) {
		t.Errorf("ran %v, want each script once:\n%s", ran, out)
	}
	for _, want := range []string{"2 scripts", "out of first", "out of second"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// What a script leaves running ends with it, not with the whole run.
func TestRunnerEndsWhatAFinishedScriptLeaves(t *testing.T) {
	dir, marks := t.TempDir(), t.TempDir()
	pid, seen := filepath.Join(marks, "pid"), filepath.Join(marks, "seen")
	write(t, filepath.Join(dir, "a.sh"), "sh -c 'trap \"\" TERM; exec sleep 60' &\necho $! >"+pid+"\n")
	// Exclusive, so it runs once the other has finished.
	write(t, filepath.Join(dir, "009-decimal.sh"), "kill -0 $(cat "+pid+") 2>/dev/null && touch "+seen+"\nexit 0\n")
	out, code := runner(t, dir)
	left, err := strconv.Atoi(strings.TrimSpace(read(t, pid)))
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v:\n%s", code, err, out)
	}
	defer func() { _ = syscall.Kill(left, syscall.SIGKILL) }()
	if _, err := os.Stat(seen); err == nil {
		t.Error("the process was running after its script had finished")
	}
}

// empty fails for anything left in a directory.
func empty(t *testing.T, dir string) {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		t.Errorf("%s left in %s", e.Name(), dir)
	}
}

func TestRunnerRemovesWhatAScriptCannotEnter(t *testing.T) {
	dir, temp := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "mkdir -p \"$1/x/y\"\ntouch \"$1/x/y/f\"\nchmod 000 \"$1/x\"\n")
	out, code := runner(t, dir, "TMPDIR="+temp)
	if code != 0 || strings.Contains(out, "left behind") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	empty(t, temp)
}

// A directory that stays is said, not hidden: the script takes away the write
// permission of the directory that holds its own.
func TestRunnerSaysWhatItCannotRemove(t *testing.T) {
	dir, temp := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "chmod 500 \"$TMPDIR/..\"\n")
	out, _ := runner(t, dir, "TMPDIR="+temp)
	if !strings.Contains(out, "left behind") {
		t.Errorf("says nothing:\n%s", out)
	}
}

func TestRunnerRefusesAGOTMPDIRThatIsNotThere(t *testing.T) {
	dir, temp := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "exit 0\n")
	missing := filepath.Join(t.TempDir(), "missing")
	out, code := runner(t, dir, "TMPDIR="+temp, "GOTMPDIR="+missing)
	if code == 0 || !strings.Contains(out, "GOTMPDIR="+missing+": not a directory") || strings.Contains(out, "Traceback") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	empty(t, temp)
}

func TestRunnerRefusesAGOTMPDIRItCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir, temp, gotmp := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "exit 0\n")
	if err := os.Chmod(gotmp, 0o500); err != nil {
		t.Fatal(err)
	}
	out, code := runner(t, dir, "TMPDIR="+temp, "GOTMPDIR="+gotmp)
	if code == 0 || !strings.Contains(out, "GOTMPDIR="+gotmp+": Permission denied") || strings.Contains(out, "Traceback") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	empty(t, temp)
}

// GOTMPDIR is on another disk on purpose: each script has its own inside it.
func TestRunnerGivesEachScriptItsOwnGOTMPDIR(t *testing.T) {
	dir, marks, gotmp := t.TempDir(), t.TempDir(), t.TempDir()
	for _, name := range []string{"a", "b"} {
		write(t, filepath.Join(dir, name+".sh"), "printf %s \"$GOTMPDIR\" >"+filepath.Join(marks, name)+"\ntouch \"$GOTMPDIR/left\"\n")
	}
	if out, code := runner(t, dir, "GOTMPDIR="+gotmp); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	a, b := read(t, filepath.Join(marks, "a")), read(t, filepath.Join(marks, "b"))
	if a == b || !strings.HasPrefix(a, gotmp+"/") || !strings.HasPrefix(b, gotmp+"/") {
		t.Errorf("GOTMPDIR %q and %q, want two inside %s", a, b, gotmp)
	}
	empty(t, gotmp)
}

// What the go command compiles for a mutant is of no use to another script, and
// all of it together filled a disk: each script has its own cache, on the disk
// of GOTMPDIR when it is set, and it is gone when the script ends.
func TestRunnerGivesEachScriptItsOwnGOCACHE(t *testing.T) {
	for _, onItsDisk := range []bool{true, false} {
		dir, marks, temp, gotmp, shared := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
		env, disk := []string{"TMPDIR=" + temp, "GOTMPDIR=", "GOCACHE=" + shared}, temp
		if onItsDisk {
			env[1], disk = "GOTMPDIR="+gotmp, gotmp
		}
		for _, name := range []string{"001-a", "002-b"} {
			write(t, filepath.Join(dir, name+".sh"), "go env GOCACHE >"+filepath.Join(marks, name)+
				"\nmkdir -p \"$GOCACHE\" && touch \"$GOCACHE/left\"\n")
		}
		// One at a time, so that the first one's is gone when the second looks.
		write(t, filepath.Join(dir, "002-b.sh"), read(t, filepath.Join(dir, "002-b.sh"))+
			"test ! -e \"$(cat "+filepath.Join(marks, "001-a")+")\"\n")
		if out, code := runner(t, dir, append(env, "MUTATION_JOBS=1")...); code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		a := strings.TrimSpace(read(t, filepath.Join(marks, "001-a")))
		b := strings.TrimSpace(read(t, filepath.Join(marks, "002-b")))
		if a == b || !strings.HasPrefix(a, disk) || !strings.HasPrefix(b, disk) {
			t.Errorf("GOCACHE %q and %q, want two inside %s", a, b, disk)
		}
		for _, d := range []string{temp, gotmp, shared} {
			empty(t, d)
		}
	}
}

func TestRunnerRunsEveryScriptAndReportsInNameOrder(t *testing.T) {
	for _, jobs := range []string{"1", "3"} {
		t.Run(jobs+" at a time", func(t *testing.T) {
			t.Parallel()
			dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
			// 001 and 008 are in the runner's list; new-toy is not.
			for name, code := range map[string]string{
				"001-decimal-division.sh": "0", "008-fhirpath.sh": "1", "034-overlaps-union.sh": "2", "new-toy.sh": "0",
			} {
				write(t, filepath.Join(dir, name), "echo "+name+" >>"+log+"\necho out of "+name+"\necho err of "+name+" >&2\nexit "+code+"\n")
			}
			out, code := runner(t, dir, "MUTATION_JOBS="+jobs)
			if code != 1 {
				t.Errorf("exit %d, want 1:\n%s", code, out)
			}
			rest := out
			for _, want := range []string{
				"001-decimal-division.sh (exit 0, ", "out of 001", "err of 001",
				"008-fhirpath.sh (exit 1, ", "034-overlaps-union.sh (exit 2, ", "new-toy.sh (exit 0, ", "out of new-toy",
				"2 of 4 scripts failed",
			} {
				_, after, ok := strings.Cut(rest, want)
				if !ok {
					t.Fatalf("no %q, or out of order, in:\n%s", want, out)
				}
				rest = after
			}
			ran := strings.Fields(read(t, log))
			started := []string{"new-toy.sh", "034-overlaps-union.sh", "008-fhirpath.sh", "001-decimal-division.sh"}
			if jobs == "1" && !slices.Equal(ran, started) {
				t.Errorf("started %v, want the unlisted first and then the longest: %v", ran, started)
			}
			if len(ran) != 4 {
				t.Errorf("ran %v, want each script once", ran)
			}
		})
	}
	t.Run("all pass", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, filepath.Join(dir, "a.sh"), "exit 0\n")
		if out, code := runner(t, dir); code != 0 {
			t.Errorf("exit %d:\n%s", code, out)
		}
	})
}

func TestRunnerRunsScriptsTogetherAndExclusiveOnesAlone(t *testing.T) {
	dir, marks := t.TempDir(), t.TempDir()
	// Each of the two waits for the other: both pass only if they run at once.
	barrier := func(mine, other string) string {
		return "cd " + marks + "\ntouch " + mine + " running-" + mine + "\ni=0\n" +
			"while [ ! -e " + other + " ]; do i=$((i+1)); [ $i -lt 100 ] || exit 1; sleep 0.05; done\n" +
			"sleep 0.3\nrm running-" + mine + "\n"
	}
	write(t, filepath.Join(dir, "a.sh"), barrier("a", "b"))
	write(t, filepath.Join(dir, "b.sh"), barrier("b", "a"))
	// In the runner's list of exclusive scripts.
	for _, name := range []string{"009-decimal.sh", "010-quantity.sh"} {
		write(t, filepath.Join(dir, name), "cd "+marks+"\n[ -z \"$(ls | grep running)\" ] || exit 1\n"+
			"[ -e a ] && [ -e b ] || exit 1\ntouch running-x\nsleep 0.3\nrm running-x\n")
	}
	if out, code := runner(t, dir, "MUTATION_JOBS=4"); code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestRunnerJobs(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.sh"), "exit 0\n")
	for _, c := range []struct {
		env  []string
		want string
	}{
		{nil, "3 at a time"},
		{[]string{"CI=true"}, strconv.Itoa(cores(t)) + " at a time"},
		{[]string{"CI=true", "MUTATION_JOBS=2"}, "2 at a time"},
	} {
		if out, _ := runner(t, dir, c.env...); !strings.Contains(out, c.want) {
			t.Errorf("%v: no %q in:\n%s", c.env, c.want, out)
		}
	}
}

// cores is the number of cores as the runner reads it.
func cores(t *testing.T) int {
	t.Helper()
	out, _ := run(t, ".", environment(), "python3", "-I", "-c", "import os; print(os.cpu_count())")
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// sleeper is a script with a grandchild that ignores SIGTERM and sleeps, so
// that only ending the whole process group ends it. It records the pid.
func sleeper(pid string) string {
	return "sh -c 'trap \"\" TERM; exec sleep 60' &\necho $! >" + pid + ".new\nmv " + pid + ".new " + pid +
		"\ntouch \"$TMPDIR/left\" \"${GOTMPDIR:-$TMPDIR}/left\"\nwait\n"
}

// interrupt starts a command, waits for the sleepers to be up, signals it and
// checks that it ends without leaving a process or a directory in temp.
func interrupt(t *testing.T, cmd *exec.Cmd, sig syscall.Signal, temp string, pids ...string) {
	t.Helper()
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	sleeping := make([]int, 0, len(pids))
	defer func() {
		// What a failing runner leaves is this test's own to end.
		for _, pid := range sleeping {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}()
	for _, path := range pids {
		if !eventually(func() bool { return read(t, path) != "" }) {
			_ = cmd.Process.Kill()
			<-done
			t.Fatalf("%s never appeared:\n%s", path, out.String())
		}
		pid, err := strconv.Atoi(strings.TrimSpace(read(t, path)))
		if err != nil {
			t.Fatal(err)
		}
		sleeping = append(sleeping, pid)
	}
	if err := cmd.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Errorf("exit 0 after %v:\n%s", sig, out.String())
		}
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("still running after %v", sig)
	}
	for _, pid := range sleeping {
		if !eventually(func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }) {
			t.Errorf("process %d outlived %v", pid, sig)
		}
	}
	left, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		// The go command keeps nothing here; anything left is a script's.
		t.Errorf("%s left after %v", e.Name(), sig)
	}
}

func eventually(ok func() bool) bool {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

func TestRunnerInterrupted(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			dir, marks, temp, gotmp := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			pids := []string{filepath.Join(marks, "a"), filepath.Join(marks, "b")}
			write(t, filepath.Join(dir, "a.sh"), sleeper(pids[0]))
			write(t, filepath.Join(dir, "b.sh"), sleeper(pids[1]))
			cmd := exec.CommandContext(t.Context(), "python3", "-I", "scripts/run-mutations.py", dir)
			cmd.Dir, cmd.Env = repoRoot, environment("TMPDIR="+temp, "GOTMPDIR="+gotmp)
			interrupt(t, cmd, sig, temp, pids...)
			empty(t, gotmp)
		})
	}
}
