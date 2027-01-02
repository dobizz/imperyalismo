# Tests that start servers

| Directory | Tests |
| --- | --- |
| `e2e/` | The game in a browser, `make test-e2e` |
| [`agents/`](agents/README.md) | A real agent client, `make agents` |
| [`load/`](load/README.md) | The length of ticks, and hostile clients, `make bench` and `make hostile` |
| [`balance/`](balance/README.md) | Matches of bots, `make balance` |

## Waiting in the browser tests

The tests must also pass on a very busy computer, which may draw two frames a second.

- After opening a page, wait with `screenReady`, and for a map with `mapReady`, both in `e2e/ready.ts`. They have longer limits than the 5 seconds that `expect` has by itself, and say what they waited for.
- Once the map is there, use `calmLoadedMap` if the test does not look at movement. Without a graphics card a map takes most of the time of a test, because each call to the page waits for a few frames.
- Do not let the number of frames decide. Wait for frames with `drawFrames`, or decide yourself when they are drawn, as the test of a moving unit in `e2e/fog.spec.ts` does.

## What a run leaves behind

`make test-e2e`, `make agents`, `make hostile`, `make agent-match`, `make test-image`, and the Go tests of `make test` and `make cover` with all their parts start their command through `server/cmd/testrun`. It gives the run a name such as `imperyalismo_e2e_1798789779_aarx7zumxrqytezk` and starts a guard for it, which is a process of its own. The command gets the name in `IMPERYALISMO_TEST_RUN`, and a directory with that name as `TMPDIR`.

Once the command ends, the guard kills the processes that it left, and removes its containers, its databases and its directory. The same happens after `kill -9`, because the system then closes the pipe between the run and its guard. If the guard dies as well, the next of these commands in any worktree removes what is left.

| What a run has | How it is found |
| --- | --- |
| Servers, browsers and other processes | `IMPERYALISMO_TEST_RUN` in their environment, or started by such a process |
| Containers | The label `IMPERYALISMO_TEST_RUN` |
| Databases of the browser tests and of `make agents` | They are called like the run, followed by `_` and a word |
| Temporary files, also those that Go calls `go-build...` and `Test...` | The directory of the run |
| Databases of Go tests, `imperyalismo_test_...` | By their age. A later Go test drops them after 6 hours, if nobody is connected |

If you add something that such a run starts, give it the name of the run in the same way.

Some commands say what they go without, and then need less:

| Option of `testrun run` | Used by | The guard needs |
| --- | --- | --- |
| None | The tests that start servers | The PostgreSQL for tests |
| `-without=databases` | `make test-image` | Docker |
| `-without=databases,containers` | The Go tests. Each test drops its own database | Nothing |

## How a live run is protected

The guard holds a lock from before anything of the run exists until everything is gone. Only a run whose lock is free counts as dead.

- A run with databases has an advisory lock with its name on the PostgreSQL for tests. PostgreSQL frees it when the guard dies.
- A run without databases has a lock on the file `lock` in its directory, with `flock`. The system frees it when the guard dies. The file says what the run goes without.

A directory without either lock is left alone, because its run may be about to begin. Age is not used, because a run can take an hour on a busy machine, or sleep for a night with the computer.

If the guard or its connection dies while the run works, the run is stopped, because others could take it for dead.

## Old leftovers

`make test-leftovers` lists the runs that have a directory or a container, the test databases on both local PostgreSQL servers, and the temporary directories from before there were guards. Nothing else removes databases on the server with your own data, or what comes from older branches. It says for each whether it is left over: it is then older than 6 hours, or half dropped, and nobody is connected, or its run is dead. `make test-leftovers DROP=yes` removes those. Of the databases it looks only at names that start with `imperyalismo_test_`, `imperyalismo_e2e_` or `imperyalismo_sweep_`, so never at your database `imperyalismo` or at `keycloak`.

It also lists a run that has no lock to be found, and never removes that. A container is listed like this if the directory of its run is gone, or if its run has another `TMPDIR`. If you know that the run is over, remove it with `docker rm --force`, with the ID from `docker ps --all --filter label=IMPERYALISMO_TEST_RUN`.

## Limits

- macOS hides the environment of its own programs, such as `make`, `bash` and `sleep`. They are found as long as what started them runs. Servers, Node.js, Go and Python are always found.
- Go tests that do not run through the targets above, such as `go test` by hand or `make bot-trial`, leave `go-build...` and `Test...` directly in the temporary directory when they are killed. So did all Go tests before they had a guard. Every Go project uses these names, so nothing here lists or removes them.
- A sweep sees only the temporary directory that it has itself, so it does not find runs with another `TMPDIR`.
