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

`make test-e2e`, `make agents`, `make hostile` and `make agent-match` start their command through `server/cmd/testrun`. It gives the run a name such as `imperyalismo_e2e_1798789779_aarx7zumxrqytezk` and starts a guard for it, which is a process of its own. The command gets the name in `IMPERYALISMO_TEST_RUN`, and a directory with that name as `TMPDIR`.

Once the command ends, the guard kills the processes that it left, and removes its containers, its databases and its directory. The same happens after `kill -9`, because the system then closes the pipe between the run and its guard. If the guard dies as well, the next of these commands in any worktree removes what is left.

| What a run has | How it is found |
| --- | --- |
| Servers, browsers and other processes | `IMPERYALISMO_TEST_RUN` in their environment, or started by such a process |
| Containers | The label `IMPERYALISMO_TEST_RUN` |
| Databases of the browser tests and of `make agents` | They are called like the run, followed by `_` and a word |
| Temporary files | The directory of the run |
| Databases of Go tests, `imperyalismo_test_...` | By their age. A later Go test drops them after 6 hours, if nobody is connected |

If you add something that such a run starts, give it the name of the run in the same way.

## How a live run is protected

The guard holds an advisory lock with the name of the run on the PostgreSQL for tests, from before anything of the run exists until everything is gone. PostgreSQL frees the lock when the guard dies. Only a run whose lock is free counts as dead. Age is not used, because a run can take an hour on a busy machine, or sleep for a night with the computer.

If the guard or its connection dies while the run works, the run is stopped, because others could take it for dead.

## Old leftovers

`make test-leftovers` lists the test databases on both local PostgreSQL servers, and the temporary directories from before there were guards. Nothing else removes those that are on the server with your own data, or that come from older branches. It says for each whether it is left over: it is then older than 6 hours, or half dropped, and nobody is connected, or its run is dead. `make test-leftovers DROP=yes` removes those. It looks only at names that start with `imperyalismo_test_`, `imperyalismo_e2e_` or `imperyalismo_sweep_`, so never at your database `imperyalismo` or at `keycloak`.

## Limits

- macOS hides the environment of its own programs, such as `make`, `bash` and `sleep`. They are found as long as what started them runs. Servers, Node.js, Go and Python are always found.
- Go calls the temporary directories of other tests `Test...` and `go-build...`, as in every project, so nothing here removes them after a killed `make test`.
