# How manade works

This page explains how a job gets from GitHub to one of your machines, which job runs next, and what happens when something stops. It is for whoever wants to know what manade will do.

This page says "machine" for a computer that runs your jobs, and "kind of job" for what a workflow names in `runs-on`.

## The parts

- **manade** itself is one container. It asks GitHub for jobs, decides where each one runs, keeps the settings and the history, and answers the API.
- **A machine** is a second container, with a Docker of its own inside. It connects to manade, starts the jobs that manade gives it, and keeps a firewall around them. You can have several, also on other computers.
- **A job** runs in a new container on a machine. The machine removes the container when the job has ended, so no job finds what another one left.

GitHub never connects to you. manade asks GitHub, and each machine calls manade.

## From GitHub to a machine

manade registers each kind of job at GitHub as a scale set, in every repository that may use it. A scale set is GitHub's name for a set of runners that take the same kind of job. For an organization on a paid plan it registers one for the whole organization, in a runner group that admits only the repositories you serve.

Then three things go on all the time:

1. manade reads which jobs wait in your repositories, and since when. A new reading begins 10 seconds after the last one, or later if GitHub's limit for requests asks for it.
2. It decides which of these jobs fit on your machines now, the oldest first. It tells each scale set to take that many.
3. When GitHub gives the scale set a job, manade registers a runner for exactly one job, and a machine starts it.

Before a runner starts, manade asks GitHub whether the repository is still private. The answer counts for one minute. If the repository has become public, or GitHub does not answer, nothing starts there.

If room is left when every waiting job has its place, manade offers it to the scale sets in turn, one place each. A job of a scale set with such a place starts within seconds. Any other job waits for the next reading first.

## Which job runs next

All repositories and accounts share one queue. The oldest job comes first, whatever repository it is from.

- A smaller job can pass a larger one that does not fit yet. Once the larger one has waited 2 minutes, manade keeps its machines free for it, and no other job passes it there. `head_reserve_ms` in the settings of the queue changes the 2 minutes.
- A kind of job can have a limit of its own, `max_runners`. A job over that limit waits for a job of the same kind to end, and holds up nobody else.
- If a kind of job names several machines, manade takes the first one in that order that has room.

[`jobs.list`](api-reference.md#get-apijobs-jobslist) shows every waiting job with its reason, and for each machine why it does not take the job now.

Sometimes GitHub does not give out a job that waits, for example because another runner with the same label took it. manade then sets that job aside for 10 minutes, and for twice as long after each further try, so that it does not hold up the others.

## While a job runs

The machine holds a job to the processors, the memory and the number of processes that its kind has. A job that needs more memory than that is ended, and its run says so.

A job may run for 2 hours at most, unless its kind sets another time. Then the machine ends it.

What a job prints goes to GitHub, and you read it there. manade keeps how the job ended, what it used and how long it waited, for 90 days at first. If a job ended badly, manade also keeps what GitHub's runner wrote about itself, for 7 days. [`runs.get`](api-reference.md#get-apirunsid-runsget), `runs.log` and `runs.diagnostics` answer with these.

## Stop, restart and update

**You can stop, restart or update manade at any time.** Running jobs go on, since they run on the machines. While manade is away, no new job starts. After the start it finds the running jobs again. If manade ended without a clean stop, GitHub holds its place for about 75 seconds before the new start gets it.

**A machine waits for its jobs.** When you stop it, it takes no new job and gives the running ones up to 3 hours. [Pause, stop and update a machine](machines.md#pause-stop-and-update-a-machine) has the details.

**A restart of the computer ends the jobs on it.** GitHub calls them failed, and you can run them again there.

**An outage of GitHub** stops nothing that runs here. manade asks again until GitHub answers.

## When you stop serving a repository

manade starts nothing new there. Jobs that wait or run there still end, and then manade removes its scale set. Until then the repository stands under `leaving`. [`repositories.stop_now`](api-reference.md#post-apirepositoriesidstop-now-repositoriesstop_now) ends them at once.

## What GitHub asks of a runner

GitHub sends no jobs to a runner that is too old. It sets the day for each version. The machine reads which version an image has, and manade warns with `runner_outdated` 49 days before that day. The images of manade get each new version, and the machines look for newer images every hour.

## Two manades for the same repositories

Only one manade can work with a scale set at a time. A second one, such as a copy that you try out, gets no job for it and says `held_by_other_pool`. Give the copy other repositories.
