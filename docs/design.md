# Architecture

A tool that an agent runs has no terminal for a question, and the agent must not be able to answer it. So candor asks in a
terminal that belongs to you, and proves the answer with a signature.

![A tool gives its plan to candor-confirm, which puts it into the waiting folder. candor-approve wait takes it from there and shows it in your terminal. Your signed yes goes back through the folder to candor-confirm, which checks the signature and tells the tool yes or no. Then the tool writes once.](architecture.svg)

The two programs never talk directly. They meet in a folder that only your user can open. `candor-approve` has the private
key, and `candor-confirm` knows only the public one. A tool in Rust can use the library `candor` for plans, checks and
approvals, with or without the two programs.

## The path of one yes

1. The tool makes a plan: the account, the target, the old and the new values, and a time when it ends. A SHA-256 hash covers all of
   it.
2. The tool starts `candor-confirm` and gives it the plan. If nobody waits for plans, the answer is a no at once, and the plan stays
   usable.
3. `candor-approve wait` shows the plan and asks. Only the word `yes` counts, and only when you type it after the question.
4. It signs the hash with your key. This approval counts for one minute and for no other plan.
5. `candor-confirm` checks the signature and ends with exit status 0.
6. The tool checks that the target did not change while you were thinking, notes that the plan runs, and writes.

Steps 1 and 6 belong to the tool. The library does them in `apply`, and docket has its own code for them.

## Three decisions

### The yes is signed

A plain "yes" in a file could come from any program that can write there. The signature also lets you answer on another
computer, with `candor-approve sign`. The price is a key that you have to make and guard.

### Files and locks in place of a server

There is no port, and nothing stays when the two programs end. A lock on the question shows if the asker is still alive. The price is
that `candor-confirm` reaches you only on the same computer and under the same user.

### The caller cannot choose who answers

The public keys stand in a settings file. No flag and no variable names another place, because an agent controls both. The price is
one more step in the setup, and a damaged file stops every write.

## Two limits

**A program that runs as your user can read the key.** It can then sign for you, or call the service without any plan. Only another
user, a container or another computer separates the two.

**The tool keeps "once".** candor says yes to one plan. If the tool forgets that the plan ran, or writes something else than
the plan shows, candor cannot see it.

[SECURITY.md](../SECURITY.md) has the details of both, and [The library](library.md) has the choices for the author of a tool.
