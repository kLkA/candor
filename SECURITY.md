# Security

Report a problem in private: on GitHub open the tab **Security** of this repository and choose **Report a vulnerability**.
Please do not open a public issue for it. There is no e-mail address for reports.

Say which version you use, what an attacker can do, and how to repeat it. Use invented data and no real token.

Only the newest version gets corrections.

## What counts

- A write that runs without a yes, runs twice, or is not the one that the plan shows.
- A token in an output, an error or a file.
- A signed approval that counts for another plan, another person or after its end.
- A settings file that is used although another user can change it.
- A plan whose text hides something from the person who reads it.

## What a started program gets

- **The program that prints the token** gets the whole environment of the process that starts it, also `PATH`. So the caller of a
  command has an influence on it. It gets nothing on standard input and has no terminal. It is stopped after two minutes, or
  when it prints more than 64 kB. Its output is never in an error.
- **The program that confirms**, when the settings file names it, gets only `PATH`, `HOME`, `USER` and `LOGNAME` with fixed
  values. In Go, `ConfirmProgram.Env` and `ConfirmProgram.Hide` decide. It is stopped at the end of the plan, or when it
  prints more than 64 kB.

## Known limits

A program that runs as the same system user can:

- copy a plan to another state folder. There the plan can run again, also one that was done or discarded, and an approval counts
  again until it ends;
- read the token, change the settings in the home folder, or type the yes in a terminal that it opened.

The README says what to do when you need more.
