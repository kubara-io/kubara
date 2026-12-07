# Maintainers

More details about our governance and how maintainers are selected can be found below.

## Governance

This document provides an initial governance structure for the kubara project.
We've deliberately kept this as simple as possible for now, but
we expect the governance to evolve as the project grows.

## Contributor

If you want to start contributing, please check out the [CONTRIBUTING.md](https://github.com/kubara-io/kubara/blob/main/CONTRIBUTING.md) in the Repo first.

In this document we describe what is needed to gain the status of maintainer. 


## Current Maintainers

| Maintainer          | E-Mail                                    | Affiliation              |
|---------------------|-------------------------------------------|--------------------------|
| Artem Lajko         | artem.lajko@iits-consulting.de            | iits-consulting          |
| Fabian Schmitt      | fabian-patrice.schmitt@digits.schwarz     | STACKIT / Schwarz Digits |
| Jan Larwig          | jan.larwig@digits.schwarz                 | STACKIT / Schwarz Digits |
| Matthias Huether    | matthias.huether@iits-consulting.de       | iits-consulting          |
| Leonhard Schulze    | leonhard_matthias.schulze@digits.schwarz  | STACKIT / Schwarz Digits |
| Rana Ashar Mehmood  | rana_ashar.mehmood@digits.schwarz         | STACKIT / Schwarz Digits |
| Felix Breuer        | felix.breuer@digits.schwarz               | STACKIT / Schwarz Digits |


kubara maintainers have write access to the kubara Repository.
They can merge their own patches or patches from others. The current maintainers
can be found in the list on top of the site. Maintainers collectively manage the 
project's resources and contributors.

This privilege is granted with some expectation of responsibility: maintainers
are people who care about the kubara project and want to help it grow and
improve. A maintainer is not just someone who can make changes, but someone who
has demonstrated their ability to collaborate with other maintainers and contributors, get the most
knowledgeable people to review code and docs, contribute high-quality code, and
follow through to fix issues (in code or tests).

A maintainer is a contributor to the project's success and a citizen helping
the project succeed.


## Becoming a Maintainer

To become a Maintainer, you need to demonstrate the following:

* commitment to the project:
  * participate in discussions, contributions, code and documentation reviews
  * perform reviews for several non-trivial pull requests,
  * contribute to several non-trivial pull requests and have them merged,
* ability to write quality code and/or documentation,
* ability to collaborate with the maintainers and community,
* understanding of how the maintainers work (policies, processes for testing and code review, etc.),
* understanding of the project's code base and coding and documentation style.

A new maintainer must reach out in Slack and communicate his will to be a maintainer. 

A 2/3 majority of maintainers must vote to approve a new maintainer. After the new maintainer 
is approved, they will be added to the github maintainer group.


## Voting

While most business in kubara is conducted by "lazy consensus", periodically
the Maintainers may need to vote on specific actions or changes.
A vote can be made in the maintainers meeting or by creating an issue to allow for public comment 
from the broader community. Any Maintainer may demand a vote be taken.

Most votes require a simple majority of all Maintainers to succeed. Maintainers
can be removed by a 2/3 majority vote of all Maintainers, and changes to this
Governance require a 2/3 vote of all Maintainers.


## Commit Signing for Maintainers

We **strongly recommend** that all maintainers sign their commits.  
Signed commits verify your identity and help ensure that changes to the repository are authentic and have not been tampered with.

### Benefits of signed commits
- Verify the author's identity
- Prevent commit forgery or alteration
- Improve trust and security in the project's history

### How to start
1. Generate a GPG key pair on your local machine.
2. Upload your **public** GPG key in your profile settings under **SSH / GPG keys**.
3. Configure Git to use your GPG key for signing.
4. Sign commits using:
   ```bash
   git commit -S -m "Your commit message"
   ```
   Push your changes as usual - Git will show a "Verified" badge next to signed commits.

For a detailed step-by-step guide, see the [Codeberg GPG key documentation](https://docs.codeberg.org/security/gpg-key/).
