# Research notebook
**56 selected works • 12 December 2026**
[Search log](queries.csv) / [Machine-readable catalogue](papers.csv) / [Standards comparison](matrix.md)

This is a scoped literature survey, not a claim to have found every paper. The search log preserves 70 targeted web queries covering the named families, predecessor systems and neighboring topics. We screened titles, abstracts, standards and relevant passages, retained design-relevant primary studies, models and a small number of surveys, and consolidated duplicate versions. Sources include author-hosted papers, conference and publisher pages, technical reports, theses and preprints. This was not a systematic, full-text meta-analysis. A link to arXiv or ePrint identifies the version consulted, without asserting its review status. The right column is a design inference or test proposal, not a quotation, measured result or author endorsement.

## Reading paths

- **Why these two lanes?** Follow P02, P13–P14 and P20–P26. Freshness, reliable delivery and confirmation of application state are different objectives.
- **Where could deployment fail?** P06–P12 and P27–P35 cover Internet deployment, reachability and churn.
- **What security do we inherit?** P36–P50 separate transport, messaging, formal analysis and handshake size. Read P46–P47 with RFC 9000 §8 before extrapolating from loopback.
- **What is left exposed?** P05 and P51–P56 give privacy comparators. Kite is not an anonymity system.

## Limits

| Study and source | Implication for Kite |
|---|---|
| P01 [A Mathematical Theory of Communication](https://people.math.harvard.edu/~ctm/home/text/others/shannon/entropy/entropy.pdf) | Use Shannon capacity only for a specified channel and noise model. A traffic trace alone supplies neither bandwidth nor SNR. |
| P02 [End-to-End Arguments in System Design](https://web.stanford.edu/class/archive/cs/cs240/cs240.1076/readings/endtoend.pdf) | Only the receiving application knows whether it installed the snapshot. Keep a distinct application receipt. |
| P03 [Impossibility of Distributed Consensus with One Faulty Process](https://groups.csail.mit.edu/tds/papers/Lynch/jacm85.pdf) | Restrict the prototype to a single writer. A global ordering service would introduce consensus assumptions absent from a display update. |
| P04 [Knowledge and Common Knowledge in a Distributed Environment](https://dl.acm.org/doi/pdf/10.1145/79147.79161) | A lost acknowledgment leaves residual uncertainty. Report an unconfirmed outcome instead of manufacturing mutual knowledge. |
| P05 [Anonymity Trilemma: Strong Anonymity, Low Bandwidth Overhead, Low Latency - Choose Two](https://doi.org/10.1109/sp.2018.00011) | Offer anonymity as a separate research problem. Model overhead and adversary visibility before making a privacy claim. |

## Transport

| Study and source | Implication for Kite |
|---|---|
| P06 [The QUIC Transport Protocol: Design and Internet-Scale Deployment](https://research.google/pubs/the-quic-transport-protocol-design-and-internet-scale-deployment/) | Incremental deployment matters. Keep kernel changes out of the experiment and separate historical gQUIC from IETF QUIC. |
| P07 [Taking a Long Look at QUIC](https://www.khoury.northeastern.edu/home/amislove/publications/QUIC-IMC.pdf) | Vary the path, operating system and implementation before generalizing a transport comparison. |
| P08 [QUIC is not Quick Enough over Fast Internet](https://ahmadhassandebugs.github.io/assets/pdf/quic_www24.pdf) | Measure host bottlenecks and goodput on fast links before extending interactive results to bulk transfers. |
| P09 [Measuring HTTP/3: Adoption and Performance](https://arxiv.org/abs/2102.12358) | Track negotiated application support separately from advertised endpoint support. |
| P10 [A QUIC Look at Web Tracking](https://petsymposium.org/popets/2019/popets-2019-0046.php) | Avoid unnecessary stable identifiers and tickets. Still assume that a network observer sees timing and endpoints. |
| P11 [Multipath QUIC: Design and Evaluation](https://multipath-quic.org/conext17-deconinck.pdf) | Evaluate multiple paths only after accounting for correlated delay and packet reordering. |
| P12 [Exploring QUIC Security and Privacy: A Comprehensive Survey on QUIC Security and Privacy Vulnerabilities, Threats, Attacks, and Future Research Directions](https://ieeexplore.ieee.org/abstract/document/10677379) | Organize a follow-up review by implementation, transport assumptions and metadata. Protocol adoption alone settles none of them. |
| P13 [Time-lined TCP (Waterloo thesis, Chapter 3)](https://cs.uwaterloo.ca/~brecht/theses/Mukherjee-MMath.pdf) | Classify updates by whether an old value still has utility. Timed expiry and supersession have distinct semantics. |
| P14 [Improving SCTP retransmission delays for time-dependent thin streams](https://link.springer.com/article/10.1007/s11042-009-0286-8) | Test quiet periods. Losing the only remaining record is materially different from losing a packet in a bulk transfer. |
| P15 [Fitting Square Pegs Through Round Pipes: Unordered Delivery Wire-Compatible with TCP and TLS](https://www.usenix.org/conference/nsdi12/technical-sessions/presentation/nowlan) | Keep a conservative compatibility mode and describe its ordering limitations. Do not require special network equipment. |
| P16 [Sidekick: In-Network Assistance for Secure End-to-End Transport Protocols](https://www.usenix.org/system/files/nsdi24-yuan.pdf) | Compare deployability against architectures that need participating network devices. No router assistance in v1. |
| P17 [Real-time-aware scheduler for multipath QUIC communications](https://www.sciencedirect.com/science/article/pii/S1084804526001724) | For future multipath work, compare messages by their usefulness at arrival instead of sending every class on the fastest historical path. |
| P18 [Media-over-Multipath-QUIC for Realtime Video Applications](https://arxiv.org/abs/2608.10741) | Some messages affect future decoding. Require independent full snapshots for the disposable lane. |
| P19 [Mowgli: Passively Learned Rate Control for Real-Time Video](https://www.usenix.org/system/files/nsdi25-agarwal.pdf) | Replay real interactive workload traces before attempting any predictive scheduling. |

## Freshness

| Study and source | Implication for Kite |
|---|---|
| P20 [The Age of Information: Real-Time Status Updating by Multiple Sources](https://ieeexplore.ieee.org/document/8469047/) | Track latest generation per source. A synchronized cross-peer clock is unnecessary for revision ordering. |
| P21 [Age of Information: An Introduction and Survey](https://dspace.mit.edu/entities/publication/ca039de7-e561-4a0f-bd3a-b92d0c436020) | Define elapsed age separately from RTT. Our first fresh arrival metric is a narrower diagnostic than a complete age integral. |
| P22 [The Age of Information in Multihop Networks](https://ahmedbedewy.github.io/osu-bedewy/multihop-journal.pdf) | A relay path accumulates its own queues. Measure end-to-end freshness at the receiver. |
| P23 [Optimizing Data Freshness, Throughput, and Delay in Multi-Server Information-Update Systems](https://arxiv.org/abs/1603.06185) | Never assert that a scheduling discipline is optimal outside the service assumptions used to prove it. |
| P24 [ACP+: An Age Control Protocol for the Internet](https://arxiv.org/abs/2210.12539) | Pair coalescing with send-rate control. Do not treat a high update rate as a freshness guarantee. |
| P25 [An Empirical Study of Ageing in the Cloud](https://tanyashreedhar.com/assets/pdf/publications/2021/Tanya_aoi_final.pdf) | Add cloud placement and timer-resolution sweeps to the next experiment. |
| P26 [Timelines: simplifying the programming of lag compensation for the next generation of networked games](https://link.springer.com/article/10.1007/s00530-012-0271-3) | Keep rendering and prediction separate from the authoritative revision. A future UI could interpolate between previews. |

## Discovery

| Study and source | Implication for Kite |
|---|---|
| P27 [Kademlia: A Peer-to-peer Information System Based on the XOR Metric](https://pdos.csail.mit.edu/~petar/papers/maymounkov-kademlia-lncs.pdf) | XOR distance finds records, not necessarily geographically near endpoints. Treat returned locations as hints. |
| P28 [The Sybil Attack](https://people.eecs.berkeley.edu/~kubitron/courses/cs294-4-F03/papers/sybil.pdf) | Self-generated keys alone cannot enforce one identity per person. Start with explicitly invited peers. |
| P29 [S/Kademlia: A Practicable Approach Towards Secure Key-Based Routing](https://publikationen.bibliothek.kit.edu/1000087134) | If a shared overlay is later justified, test lookup diversity versus overhead and added identity assumptions. |
| P30 [Design and evaluation of IPFS: A storage layer for the decentralized web](https://www.plrd.org/publications/trautwein2022) | Measure availability and time to a usable route separately from the cryptographic handshake. |
| P31 [Passively Measuring IPFS Churn and Network Size](https://arxiv.org/abs/2205.14927) | Expire stale addresses and measure rediscovery as nodes leave. Never equate a stale record with a valid peer. |
| P32 [Large-Scale Measurement of NAT Traversal for the Decentralized Web: A Case Study of DCUtR in IPFS](https://arxiv.org/abs/2604.12484) | Test the full discovery funnel with permission on varied networks. Report failed coordination and relay costs. |
| P33 [Peer-to-Peer Communication Across Network Address Translators](https://www.usenix.org/conference/2005-usenix-annual-technical-conference/peer-peer-communication-across-network-address) | Direct communication depends on network behavior. Keep a supported relay option in the design roadmap. |
| P34 [Characterization and Measurement of TCP Traversal through NATs and Firewalls](https://www.usenix.org/legacy/event/imc05/tech/full_papers/guha/guha_html/index.html) | A TCP path cannot be assumed to work merely because UDP was unavailable. Provision both explicitly. |
| P35 [Performance Evaluation of WebRTC Data Channels](https://cris.vtt.fi/en/publications/performance-evaluation-of-webrtc-data-channels/) | Compare ordered and unordered WebRTC channels on equivalent message sizes and include signaling time. |

## Trust

| Study and source | Implication for Kite |
|---|---|
| P36 [A Cryptographic Analysis of the TLS 1.3 Handshake Protocol](https://link.springer.com/article/10.1007/s00145-021-09384-1) | Anchor the channel in a standard implementation. State the exclusions from its model, including provisioning and endpoint compromise. |
| P37 [WireGuard: Next Generation Kernel Network Tunnel](https://www.ndss-symposium.org/ndss2017/ndss-2017-programme/wireguard-next-generation-kernel-network-tunnel/) | Benchmark an actual tunnel carrying UDP, with its own network stack and key lifecycle. |
| P38 [A Mechanised Cryptographic Proof of the WireGuard Virtual Private Network Protocol](https://bblanche.gitlabpages.inria.fr/publications/LippBlanchetBhargavanEuroSP19.pdf) | Do not generalize a proof of WireGuard properties to a gVisor benchmark adapter or an application acknowledgment protocol. |
| P39 [Noise Explorer — Fully Automated Modeling and Verification for Arbitrary Noise Protocols](https://eprint.iacr.org/2018/766.pdf) | Noise pattern selection defines authentication assumptions. Avoid assembling a new handshake pattern in the prototype. |
| P40 [A Formal Security Analysis of the Signal Messaging Protocol](https://css.csail.mit.edu/6.858/2024/readings/signal-formal.pdf) | Account for asynchronous messaging and key compromise separately from transport confidentiality. |
| P41 [The Double Ratchet — Security Notions, Proofs, and Modularization for the Signal Protocol](https://eprint.iacr.org/2018/1037.pdf) | Recovery after compromise needs fresh secrets and explicit ratchet assumptions. A live TLS session supplies no such application ratchet. |
| P42 [TreeKEM: A Modular Machine-Checked Symbolic Security Analysis](https://eprint.iacr.org/2025/410.pdf) | A group extension requires reasoning about tree updates, membership and epochs beyond a two-party stream. |
| P43 [Key Agreement for Decentralized Secure Group Messaging with Strong Security Guarantees](https://doi.org/10.1145/3460120.3484542) | Asynchronous group key agreement is a separate design problem. Do not improvise a broadcast key. |

## Quantum

| Study and source | Implication for Kite |
|---|---|
| P44 [A Systems-Level Performance Study of Post-Quantum TLS with ML-KEM and ML-DSA in Modern OpenSSL](https://www.mdpi.com/2078-2489/17/11/1098) | Profile certificate work and packet effects separately. Results for OpenSSL cannot be transplanted into a Go implementation. |
| P45 [Post-Quantum TLS without handshake signatures](https://kemtls.org/publication/kemtls/) | Alternative KEM-based authentication is research to compare, not a reason to change the standard TLS transcript here. |
| P46 [PQC Migration: End-to-End Performance Profiling of Quantum Cryptographic Algorithms in QUIC](https://arxiv.org/abs/2612.10400) | Track handshake bytes as well as elapsed time. Check when larger authentication flights hit QUIC address-validation constraints. |
| P47 [Predicting transport-induced latency thresholds in post-quantum TLS 1.3 and QUIC handshakes](https://arxiv.org/abs/2612.12600) | A small increase in handshake bytes can cross a packet or flight boundary. Test shaped paths before predicting WAN latency. |
| P48 [Security Analysis of Signal’s PQXDH Handshake](https://d3ccyth396mz21.cloudfront.net/publications/security-analysis-of-signals-pqxdh-handshake) | PQXDH addresses an asynchronous enrollment problem. Our invited online peers deliberately require both endpoints to be present. |
| P49 [Bundled Authenticated Key Exchange — A Concrete Treatment of (Post-Quantum) Signal’s Handshake Protocol](https://eprint.iacr.org/2025/040.pdf) | Use explicit security goals for a bundle service if adding offline session initiation later. |
| P50 [Post-quantum WireGuard](https://eprint.iacr.org/2020/379.pdf) | Separate research variants of WireGuard from the protocol actually measured. |

## Privacy

| Study and source | Implication for Kite |
|---|---|
| P51 [Tor: The Second-Generation Onion Router](https://www.usenix.org/conference/13th-usenix-security-symposium/tor-second-generation-onion-router) | Distinguish endpoint separation from transport encryption. Kite intentionally accepts direct endpoint exposure. |
| P52 [Never Been KIST — Tor’s Congestion Management Blossoms with Kernel-Informed Socket Transport](https://www.usenix.org/system/files/conference/usenixsecurity14/sec14-paper-jansen.pdf) | Observe scheduling delays across relay queues when adding relayed routes. |
| P53 [Online Website Fingerprinting: Evaluating Website Fingerprinting Attacks on Tor in the Real World](https://www.usenix.org/conference/usenixsecurity22/presentation/cherubin) | Test the leakage of timing and sizes with an explicit observer model before asserting metadata protection. |
| P54 [Vuvuzela: scalable private messaging resistant to traffic analysis](https://dspace.mit.edu/entities/publication/49fb685e-77bb-47ba-a433-5b3b5a94f0f6) | Cover traffic can change privacy properties at substantial cost. No cover traffic is included in the prototype. |
| P55 [The Loopix Anonymity System](https://www.usenix.org/system/files/conference/usenixsecurity17/sec17-piotrowska.pdf) | Mixing adds waiting time. A privacy mode would need different latency objectives. |
| P56 [Metadata-Private Voice Communication over Tor using Post-Quantum Key Encapsulation](https://arxiv.org/abs/2611.27909) | Evaluate endpoint privacy separately from post-quantum key establishment, including the added cost on interactive paths. |
