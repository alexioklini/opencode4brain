"""First names and their short forms (since 1.10.2, operator 17.12.2026).

Two uses: a capitalised word next to a known first name is a person (»Klinsky Alex«, »Alex
Klinsky«), also where only patterns search (large texts); and a known person is masked under the
usual short and long forms of the first name too (»Alexander Klinsky« → »Alex Klinsky«).

The list holds first names common in Austria, Germany and Switzerland, and those of the larger
groups living there (Balkan, Turkish, Italian, English, Eastern European). It is written by hand;
names that are also ordinary words (»Ernst«, »Rosa«, »Roman«, »Mark«, »Frank«, »Will«) are in
AMBIGUOUS: they count only next to a name word that is not a common noun, and never alone.
"""

from __future__ import annotations

_NAMES = """
aaron abdul abdullah achim ada adam adelheid adem adnan adolf adrian adriana agata agathe agnes ahmad ahmed ahmet
aida aisha alain alan albert alberta albin aleksandar aleksandra alena alessandra alessandro alessia alex alexa
alexander alexandra alexandru alexej alexis alfons alfred alfreda ali alice alicia alina aline alisa alma alois
aloisia alwin amalia amelie amelia amina amir amira ana anastasia andi andrea andreas andrej andrzej andy aneta
angela angelika angelo anika anita anja anke ann anna annabell annabelle anne anneliese annemarie annette anni
annika anton antonia antonio anja arda arif armin arne arno arnold arthur artur aslan astrid august augustin
aurelia axel aylin ayse aysel aysun bärbel balthasar barbara bastian beate beatrice beatrix belinda ben benedikt
benjamin benno bernadette bernd bernhard bert berta bertha bettina bianca birgit birgitta björn bogdan boris
branka brigitte bruno burak burkhard caroline carina carla carlo carlos carmen carolin carsten caspar cäcilia
celina cem charlotte chiara chris christa christian christiane christina christine christoph christopher clara
claudia claudio clemens constanze cornelia corinna cristina dagmar damian dana daniel daniela danijel danilo
daria darko david davide dejan denis deniz denise diana dieter dietmar dietrich dimitri dirk djordje dominik
dominika dora doris dorothea dragan dražen edith eduard edwin egon ekaterina elena eleonora elfriede elias elif
elisa elisabeth elise eliza elke ella ellen elmar elvira emanuel emil emilia emily emina emine emir emma emre
enrico erhard eric erich erik erika erna ernestine erwin esra esther eugen eva evelin evelyn ewald fabian fabienne
fabio fatima fatma felix ferdinand filip finn florian franz franziska frauke frederik freya friederike friedrich
fritz gabi gabriel gabriela gabriele georg georgios gerald gerd gerda gerhard gerlinde gernot gerold gert gertraud
gertrud gisela gitta giulia giuseppe goran gottfried greta gregor grete gudrun guido gülsen gunter günter günther
gustav hakan halil hanna hannah hannelore hannes hans hansjörg hanspeter harald hasan hatice heidemarie heidi heike
heiko heinrich heinz helena helene helga helmut helmuth henning henrik herbert hermann hertha hilde hildegard
hubert hüseyin hugo ibrahim ida igor ilse ilona ina ines inge ingeborg ingo ingrid irene iris irina irmgard isabel
isabella isabelle ismail ivan ivana ivo jacqueline jakob jan jana janina janine jannik jasmin jasmina jelena jens
jessica joachim jochen johann johanna johannes jonas jonathan josef josefa josefine joseph jovana judith julia
julian juliane julius jürgen justin jutta kai karin karina karl karla karl-heinz karolina kasimir katarina
katharina kathrin katja katrin kemal kerstin kevin kilian kim klara klaus konrad konstantin kristina kurt lara
laura lea lena leni leo leon leonard leonhard leonie leopold lilli lilly lina linda lisa lorenz lotte louis luca
lucas lucia ludwig luis luisa lukas lutz luka magdalena maja manfred manuel manuela marcel marco marcus margarete
margit margot maria marian mariana marianne marie marija marina mario marion marius marko markus marlene marta
martha martin martina mathias matthias max maximilian mehmet melanie melina melissa merve michael michaela
michel milan milena miriam mirjam mohamed mohammed monika moritz murat mustafa nadine nadja natalie natascha
nathalie nermin nicola nicole niklas nikola nikolaus nina noah norbert nora oliver olga oskar otto patricia
patrick paul paula pauline peter petra philipp philippa pia rainer ralf ralph raphael rebecca regina reinhard
reinhold renate rene rené richard rita robert roberta robin roland rolf rosemarie rudolf ruth sabine sabrina
sandra sara sarah sascha sebastian selina selma serkan sigrid silke silvia simon simone sofia sonja sophia sophie
stefan stefanie stephan stephanie susanne svenja sven sylvia tamara tanja tatjana theo theodor theresa therese
thomas thorsten tim timo tina tobias tom tomislav torsten ulf ulla ulrich ulrike ursula uta ute uwe valentin
valentina vanessa vera verena veronika viktor viktoria vincent volker walter waltraud wenzel werner wilfried
wilhelm wilhelmine willi wolfgang xaver yasemin yasin yusuf yvonne zeynep zoe zoran
alois anderl ferdl franzi gerti gusti hansi heini kathi lisi mitzi peppi poldi resi sepp seppi toni vroni wastl
alex alexa andi babsi basti beni bine chris conny dani didi elli feli flo franzi gabi geli hanni isi jo joe jojo
jule kati kathi klausi lena leni lisa lotte lu lukas mani matze max maxi micha michi mike moni nico niki olli
pauli rafi resi rudi sabsi sandy sascha seppl steffi steffen susi tina tobi toni uli vicky wolfi
"""

# Short form → full forms (and the other way round): a person known under one is masked under all.
SHORT_FORMS: dict[str, tuple[str, ...]] = {
    "alex": ("alexander", "alexandra", "alexis"), "sascha": ("alexander", "alexandra"),
    "andi": ("andreas", "andrea"), "anderl": ("andreas",), "babsi": ("barbara",), "basti": ("sebastian",),
    "beni": ("benjamin", "benedikt"), "ben": ("benjamin", "benedikt"), "bine": ("sabine",),
    "chris": ("christian", "christoph", "christopher", "christina", "christine"), "conny": ("cornelia",),
    "dani": ("daniel", "daniela"), "didi": ("dietmar", "dieter"), "elli": ("elisabeth", "elena"),
    "lisi": ("elisabeth",), "lisa": ("elisabeth",), "feli": ("felix", "felicitas"), "ferdl": ("ferdinand",),
    "flo": ("florian",), "franzi": ("franziska", "franz"), "gabi": ("gabriele", "gabriela"),
    "geli": ("angelika",), "gerti": ("gertrude", "gertraud", "gertrud"), "gusti": ("august", "augustin", "auguste"),
    "hansi": ("hans", "johann"), "hans": ("johann", "johannes"), "hannes": ("johannes", "johann"),
    "hanni": ("hannelore", "johanna"), "heini": ("heinrich",), "heinz": ("heinrich",), "isi": ("isabella", "isabel"),
    "jo": ("johannes", "josef", "johanna"), "joe": ("josef", "joseph"), "jule": ("julia", "juliane"),
    "kathi": ("katharina", "kathrin"), "kati": ("katharina", "kathrin"), "klausi": ("klaus",), "klaus": ("nikolaus",),
    "lena": ("helena", "magdalena"), "leni": ("helene", "magdalena"), "lotte": ("charlotte",),
    "lu": ("ludwig", "lukas", "luisa"), "mani": ("manfred",), "matze": ("matthias",), "max": ("maximilian",),
    "maxi": ("maximilian",), "micha": ("michael",), "michi": ("michael", "michaela"), "mike": ("michael",),
    "mitzi": ("maria",), "moni": ("monika",), "nico": ("nikolaus", "nicolas", "nicola"), "niki": ("nikolaus", "nikola"),
    "olli": ("oliver",), "pauli": ("paul", "paula"), "peppi": ("josef",), "sepp": ("josef",), "seppi": ("josef",),
    "seppl": ("josef",), "poldi": ("leopold",), "rafi": ("raphael",), "resi": ("theresa", "therese"),
    "rudi": ("rudolf",), "sabsi": ("sabine",), "sandy": ("sandra",), "steffi": ("stefanie", "stephanie"),
    "susi": ("susanne",), "tina": ("christina", "martina"), "tobi": ("tobias",), "toni": ("anton", "antonia"),
    "tom": ("thomas",), "uli": ("ulrich", "ulrike"), "vicky": ("viktoria",), "vroni": ("veronika",),
    "wastl": ("sebastian",), "wolfi": ("wolfgang",), "willi": ("wilhelm",), "fritz": ("friedrich",),
    "gretl": ("margarete",), "grete": ("margarete",), "theo": ("theodor",),
    "bernd": ("bernhard",), "gerd": ("gerhard",), "gert": ("gerhard",),
}

# First names that are also ordinary words: never alone, only next to a name that is no common noun.
AMBIGUOUS = frozenset("""ernst rosa roman mark frank kai kim tim tom ben max uli jo lu flo isi lisa lena tina
gabi hans august heinz kurt otto ida ina ella eva vera florence grace
""".split())

FIRST_NAMES = frozenset(_NAMES.split()) | AMBIGUOUS | frozenset(SHORT_FORMS) | frozenset(n for full in SHORT_FORMS.values() for n in full)


def is_first_name(word: str) -> bool:
    """A known first name, also a double one with a hyphen whose parts are (»Anna-Lena«; since 1.11.2)."""
    low = word.lower()
    return low in FIRST_NAMES or ("-" in low and all(part in FIRST_NAMES for part in low.split("-")))


def other_forms(first: str) -> set[str]:
    """The other usual forms of a first name: its short forms and the full forms it is short for,
    in the way it was written (»Alexander« → »Alex«, »Sascha«; »Alex« → »Alexander«, »Alexandra«)."""
    low = first.lower()
    out = set(SHORT_FORMS.get(low, ()))
    out |= {short for short, fulls in SHORT_FORMS.items() if low in fulls}
    # a short form's other full forms are not this person's (»Alex« of »Alexander« is not »Alexandra«)
    out.discard(low)
    if first.isupper():
        return {name.upper() for name in out}
    return {name[:1].upper() + name[1:] for name in out}
