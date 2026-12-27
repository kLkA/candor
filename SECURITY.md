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
- A private key that leaves its file.

## What the programs do

- They make no network connection and start no other program.
- `candor-approve` reads the key file and the plan, and writes the new key file. `sign` prints the approval and stores nothing.
- `candor-confirm` and `candor-approve wait` meet in the folder `~/.local/state/candor/waiting`, which only you can open. Links and files of
  other users in it are refused.
- A yes is always signed. It covers the hash of the whole plan, your name, the time and the end. The answer of `wait` works for one minute.
- The question names the service, the account, the target and the whole change. The first three stand again right above the answer. Control characters, marks of direction and characters
  without a width are shown as codes.
- That a plan runs once is the work of the tool that applies it. The library does it with a note on the disk.

In the library, the program of `command_token` gets the whole environment of the process that starts it, and its output is never in an error.
The program of `ConfirmProgram` gets only the variables that the caller of the library names. Both have no terminal, and both are stopped at
the end of their time or when they print more than 64 kB. A process that such a program leaves behind when it ends by itself keeps running.

## How the answer is protected

**The settings.** Only a file names the keys that count: `/etc/candor/settings.json`, then `~/.config/candor/settings.json`. A flag or
a variable would be simple, but an AI agent sets both and could name `/usr/bin/true`. The home folder comes from the user database,
because the caller also sets `HOME`. Root can own the file in `/etc`, and it wins, so a file in the home folder cannot weaken it. The
owner and the mode of each folder above the file count too. A bad file stops every write.

**The waiting folder.** `candor-confirm` holds a lock on its question, and the system frees the lock when the process ends in any way.
So you never see a question whose asker is gone. `candor-approve wait` holds a lock too, and without it the answer is a no at once. An
answer that was there before the question is deleted. Who can write to the folder, but does not have the key, can say no and cannot
say yes.

**The signature.** It covers fixed lines and not JSON, because JSON has many forms for the same value. The lines are the domain
`candor approval v1`, the hash, the name, and both times in UTC. The domain keeps a signature that the key made for another purpose
from being an approval. `sign` checks that the hash fits the content that you read. A bad approval is an error and not a no: the
plan stays usable, and you can sign again.

**The text of a plan.** Every value is treated as foreign. Controls, marks of direction and characters without a width are shown as
`\x1b`, `\u202e` or `\n`, and a tab is shown too. The joiner and the picture sign of an emoji stay only inside an emoji. A value of
several lines has a sign before each line, and a quote inside a value is `\"`, so a value cannot look like a line of the plan.

## Known limits

A plan has a payload, the input of the write for the tool. The question does not show it, only that it is there. Everybody can make a plan with a
right hash whose changes look harmless and whose payload does something else, and a person would say yes to it. candor cannot find that, because
only the tool understands its payload. **A tool must compare the payload with the target, the changes and the warnings before it writes, and
refuse a plan that does not match.** docket does it for every plan. A tool that does not do it must not take plans from others.

A program that runs as the same system user can:

- read your private key, when nothing else protects the file, and sign with it;
- change the settings in your home folder, or type the yes in a terminal that it opened;
- copy a plan of a tool to another state folder. There the plan can run again, and an approval counts again until it ends;
- read the token of the tool and call the service without any plan.

So give an approval a short life with `--for`. When you need more, run the agent as another user or in a container, and keep the key where it
cannot read it.
