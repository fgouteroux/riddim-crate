# Préparer un set avec une IA

[In English](with-an-ai.md)

Demande un set à une IA, avec tes mots. Elle connaît les chansons d'un style ou d'une époque, RiddimCrate connaît ta bibliothèque et ce qui peut se mixer.

> Fais-moi un set de soirée d'une heure, années 90-2000, avec un peu de rap, de pop et de génériques.

C'est facultatif. La fenêtre de RiddimCrate fait tout le reste sans IA.

## Ce qu'il te faut

- RiddimCrate pour Windows, plus récent que la version 0.0.4. Ouvre-le une fois et choisis ton dossier de musique : l'IA utilise le même.
- Une IA **qui peut lancer des commandes sur ton ordinateur**, voir le tableau plus bas.
- Le skill : un seul fichier texte, [`SKILL.md`](../skills/riddimcrate-set/SKILL.md), qui explique à l'IA comment utiliser RiddimCrate.

Garde `RiddimCrate.exe` dans Documents, Téléchargements ou sur le bureau, pour que l'IA le trouve. S'il est ailleurs, elle te demande où.

## Quelle IA ?

Le skill suit un format ouvert, [Agent Skills](https://agentskills.io), que beaucoup d'outils savent lire. Seul le dossier change.

| Outil | Dossier du skill, dans `%USERPROFILE%` | Pour l'appeler par son nom | Testé |
| --- | --- | --- | --- |
| Claude Code, aussi dans l'application Claude | `.claude\skills` | `/riddimcrate-set` | Oui |
| Application ChatGPT pour ordinateur, avec Codex | `.agents\skills` | `@`, puis choisis-le | Non |
| Codex CLI, ou son extension | `.agents\skills` | `$riddimcrate-set` | Non |
| GitHub Copilot CLI | `.agents\skills` | Demande un set | Non |
| Gemini CLI | `.agents\skills` | Demande un set | Non |

Les lignes non testées viennent de la documentation de chaque outil, lue en décembre 2026.

**Un chat dans une page web ne suffit pas**, que ce soit ChatGPT, Claude ou Gemini. Il ne peut ni lire ta bibliothèque ni lancer RiddimCrate : il ne pourrait qu'inventer une liste. C'est pareil pour une tâche qui tourne dans le cloud.

## Installer le skill

Pour Claude Code, colle ceci dans PowerShell :

```powershell
$d = "$env:USERPROFILE\.claude\skills\riddimcrate-set"
New-Item -ItemType Directory -Force $d | Out-Null
Invoke-WebRequest -UseBasicParsing "https://raw.githubusercontent.com/fgouteroux/riddim-crate/main/skills/riddimcrate-set/SKILL.md" -OutFile "$d\SKILL.md"
```

Pour les autres, remplace `.claude` par `.agents` dans la première ligne. Puis redémarre l'outil.

À la main : télécharge `SKILL.md`, et mets-le dans un dossier nommé `riddimcrate-set`, dans le dossier du tableau.

## Demander un set

Pas besoin de nommer le skill ni le programme. Quelques exemples :

- « Un set lovers rock d'une heure qui monte doucement. »
- « 45 minutes autour de Murder She Wrote et Bam Bam, en versions clean seulement. »
- « Un warm up roots d'une heure, sans remix. »

Ensuite :

1. L'IA cherche dans ta bibliothèque les titres que tu as cités, et d'autres du même style.
2. RiddimCrate les met dans un ordre qui peut se mixer, selon le tempo et la tonalité.
3. Tu reçois un tableau. Demande des changements : « enlève le numéro 4 », « plus de rap au début ».
4. Dis oui, avec Serato fermé. La bibliothèque est sauvegardée, puis le set est enregistré dans la crate `Auto - Sets`.
5. Dans Serato, clique sur la colonne `#` pour voir les morceaux dans l'ordre du set.

## Les autorisations

L'IA peut te demander la permission avant de lancer une commande. C'est normal.

- `-find`, `-folders`, `-list`, `-list-riddim` et `-set` ne font que lire.
- `-save-set` écrit : une sauvegarde dans ton dossier Musique ou celui que tu as choisi, la crate dans Serato, et des lignes dans le journal. Les outils qui travaillent dans un espace protégé, comme Codex, peuvent demander une permission à ce moment, car ces endroits sont hors de leur dossier.

Inutile de donner à l'IA un accès complet à l'ordinateur.

## Vie privée

RiddimCrate n'envoie toujours rien. Mais l'IA est un service en ligne : ta demande, et les titres, artistes et noms de dossiers trouvés, sont envoyés à l'entreprise qui la fait tourner. Les fichiers de musique ne sont pas envoyés.

## Si ça ne marche pas

| Problème | Quoi faire |
| --- | --- |
| L'IA répond par une liste, sans chercher | Vérifie que le skill est dans le bon dossier, redémarre l'outil, et appelle le skill par son nom |
| Elle dit que RiddimCrate est trop ancien | Télécharge la dernière version |
| Peu de morceaux sont trouvés | Il leur faut un BPM. Analyse-les dans Serato |
| Rien n'est enregistré | Ferme Serato, et redemande |

L'IA peut se tromper sur un style ou un artiste. Écoute avant de jouer.
