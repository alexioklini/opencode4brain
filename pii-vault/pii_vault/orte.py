"""Places everybody knows: they stay readable (since 1.7.6).

A country, a federal state, an island, a holiday region or a large city on its own names nobody –
»Urlaub auf Kreta«, »Reise nach Ägypten«, »Termin in Wien« – and masking it made mails and plans
hard to read for the model (the owner, 13.12.2026). Small places stay masked: together with a
name they can say a lot (»Herr Gruber aus Unterweißenbach«). An address stays masked as a whole
(STREET_ADDRESS, a pattern, beats the model's place).

The list is fixed and short on purpose: countries (German and English names), the states of
Austria, Germany and Switzerland, cities of about 100 000 inhabitants and more in the DACH
countries, capitals and large cities of the world, and regions and islands people travel to.
Spelling is compared as `normalize.fold_german` does (Ägypten = Aegypten), case ignored.
"""

import re

from .normalize import fold_german

COUNTRIES = """
Afghanistan Ägypten Albanien Algerien Andorra Angola Argentinien Armenien Aserbaidschan Äthiopien Australien
Bahamas Bahrain Bangladesch Barbados Belarus Weißrussland Belgien Belize Benin Bhutan Bolivien Bosnien
Bosnien-Herzegowina Botswana Brasilien Brunei Bulgarien Burkina Faso Burundi Chile China Costa Rica Dänemark
Deutschland Dominikanische Republik Dschibuti Ecuador Elfenbeinküste El Salvador Eritrea Estland Eswatini
Fidschi Finnland Frankreich Gabun Gambia Georgien Ghana Griechenland Grönland Großbritannien Guatemala Guinea Guyana
Haiti Honduras Indien Indonesien Irak Iran Irland Island Israel Italien Jamaika Japan Jemen Jordanien Kambodscha
Kamerun Kanada Kap Verde Kasachstan Katar Kenia Kirgisistan Kolumbien Kongo Korea Südkorea Nordkorea Kosovo
Kroatien Kuba Kuwait Laos Lesotho Lettland Libanon Liberia Libyen Liechtenstein Litauen Luxemburg Madagaskar Malawi
Malaysia Malediven Mali Malta Marokko Mauretanien Mauritius Mexiko Moldau Moldawien Monaco Mongolei Montenegro Mosambik
Myanmar Namibia Nepal Neuseeland Nicaragua Niederlande Holland Niger Nigeria Nordmazedonien Mazedonien Norwegen Oman
Österreich Pakistan Palästina Panama Paraguay Peru Philippinen Polen Portugal Ruanda Rumänien Russland Sambia
San Marino Saudi-Arabien Schweden Schweiz Senegal Serbien Seychellen Sierra Leone Simbabwe Singapur Slowakei
Slowenien Somalia Spanien Sri Lanka Sudan Südafrika Südsudan Suriname Syrien Tadschikistan Taiwan Tansania
Thailand Togo Tschechien Tschechische Republik Tunesien Türkei Turkmenistan Uganda Ukraine Ungarn Uruguay Usbekistan
Vatikan Venezuela Vereinigte Arabische Emirate Emirate VAE Vereinigtes Königreich Vereinigte Staaten USA
Amerika England Schottland Wales Nordirland Vietnam Zentralafrikanische Republik Zypern Europa Asien Afrika
Nordamerika Südamerika Lateinamerika Ozeanien Antarktis Skandinavien Balkan Baltikum Karibik Orient Nahost
Egypt Albania Algeria Argentina Armenia Australia Austria Belgium Bolivia Brazil Bulgaria Cambodia Cameroon Canada
Colombia Croatia Cuba Cyprus Czechia Denmark Ecuador Estonia Ethiopia Finland France Georgia Germany Greece Hungary
Iceland India Indonesia Iraq Ireland Italy Japan Jordan Kazakhstan Kenya Latvia Lebanon Lithuania Luxembourg Malaysia
Mexico Morocco Netherlands Norway Pakistan Peru Philippines Poland Portugal Romania Russia Serbia Singapore Slovakia
Slovenia Spain Sweden Switzerland Thailand Tunisia Turkey Ukraine Vietnam Europe Asia Africa America
United Kingdom United States UK Scotland Ireland
"""

STATES = """
Wien Niederösterreich Oberösterreich Steiermark Kärnten Salzburg Tirol Vorarlberg Burgenland Südtirol Osttirol
Bayern Baden-Württemberg Berlin Brandenburg Bremen Hamburg Hessen Mecklenburg-Vorpommern Niedersachsen
Nordrhein-Westfalen Rheinland-Pfalz Saarland Sachsen Sachsen-Anhalt Schleswig-Holstein Thüringen
Zürich Bern Luzern Uri Schwyz Obwalden Nidwalden Glarus Zug Freiburg Solothurn Basel Schaffhausen Appenzell
St. Gallen Graubünden Aargau Thurgau Tessin Waadt Wallis Neuenburg Genf Jura
"""

CITIES = """
Wien Graz Linz Salzburg Innsbruck Klagenfurt Villach Wels St. Pölten Sankt Pölten Dornbirn Bregenz Eisenstadt
Steyr Leoben Krems Wiener Neustadt Feldkirch Bludenz Kufstein Bad Ischl Kitzbühel Zell am See
Berlin Hamburg München Köln Frankfurt Stuttgart Düsseldorf Leipzig Dortmund Essen Bremen Dresden Hannover Nürnberg
Duisburg Bochum Wuppertal Bielefeld Bonn Münster Mannheim Karlsruhe Augsburg Wiesbaden Mönchengladbach Gelsenkirchen
Aachen Braunschweig Chemnitz Kiel Halle Magdeburg Freiburg Krefeld Mainz Lübeck Erfurt Oberhausen Rostock Kassel
Hagen Potsdam Saarbrücken Hamm Ludwigshafen Oldenburg Mülheim Osnabrück Leverkusen Darmstadt Heidelberg Solingen
Regensburg Herne Paderborn Neuss Ingolstadt Offenbach Fürth Würzburg Ulm Heilbronn Pforzheim Wolfsburg Göttingen
Bottrop Reutlingen Koblenz Bremerhaven Recklinghausen Bergisch Gladbach Erlangen Jena Remscheid Trier Salzgitter
Moers Siegen Hildesheim Cottbus Passau Rosenheim Konstanz Garmisch-Partenkirchen Lindau
Zürich Genf Basel Lausanne Bern Winterthur Luzern St. Gallen Lugano Biel Davos St. Moritz Zermatt Vaduz
Paris London Rom Madrid Barcelona Lissabon Porto Amsterdam Brüssel Kopenhagen Stockholm Oslo Helsinki Dublin
Edinburgh Prag Budapest Warschau Krakau Bratislava Pressburg Ljubljana Laibach Zagreb Belgrad Sarajevo Sofia Bukarest
Athen Istanbul Ankara Moskau Kiew Kyjiw Minsk Riga Tallinn Vilnius Wilna Reykjavik Valletta Nikosia Luxemburg
Mailand Venedig Florenz Neapel Turin Bologna Verona Triest Genua Pisa Palermo Bozen Meran Trient Sevilla Valencia
Málaga Malaga Bilbao Marseille Lyon Nizza Bordeaux Straßburg Toulouse Monaco Manchester Liverpool Birmingham
Glasgow Rotterdam Den Haag Antwerpen Brügge Göteborg Malmö Bergen Danzig Breslau Posen Brünn Pilsen Salonika
Thessaloniki Dubrovnik Split Zadar Pula Rovinj Opatija Antalya Izmir Bodrum
New York Washington Chicago Los Angeles San Francisco Boston Miami Las Vegas Seattle Toronto Montreal
Vancouver Mexiko-Stadt Havanna Rio de Janeiro São Paulo Buenos Aires Santiago Lima Bogotá
Kairo Hurghada Scharm el-Scheich Luxor Marrakesch Casablanca Tunis Kapstadt Johannesburg Nairobi Sansibar
Dubai Abu Dhabi Doha Jerusalem Tel Aviv Beirut Amman Riad Teheran Bagdad Damaskus Neu-Delhi Delhi Mumbai
Bangkok Phuket Singapur Hongkong Peking Shanghai Tokio Tokyo Osaka Seoul Taipeh Manila Jakarta Kuala Lumpur Hanoi
Sydney Melbourne Auckland Vienna Munich Cologne Prague Rome Lisbon Brussels Copenhagen Warsaw Athens Moscow Kyiv
Geneva Zurich Milan Venice Florence Naples Cairo Beijing
"""

REGIONS = """
Kreta Rhodos Kos Korfu Santorin Mykonos Naxos Zakynthos Kefalonia Chalkidiki Peloponnes Sardinien Sizilien Korsika
Elba Capri Ischia Mallorca Menorca Ibiza Formentera Balearen Kanaren Teneriffa Gran Canaria Fuerteventura Lanzarote
La Palma Madeira Azoren Algarve Andalusien Katalonien Costa Brava Costa del Sol Toskana Umbrien Ligurien
Venetien Piemont Lombardei Apulien Kalabrien Gardasee Comer See Lago Maggiore Dolomiten Provence Côte d'Azur
Riviera Bretagne Normandie Elsass Burgund Korsika Dalmatien Istrien Krk Hvar Brač Rügen Sylt Usedom Föhr Amrum
Norderney Borkum Helgoland Fehmarn Bodensee Schwarzwald Allgäu Ostsee Nordsee Alpen Wachau Salzkammergut Zillertal
Ötztal Stubaital Montafon Pinzgau Pongau Lungau Ennstal Mühlviertel Waldviertel Weinviertel Innviertel Wörthersee
Attersee Wolfgangsee Mondsee Traunsee Neusiedler See Achensee Arlberg Lech Ischgl Sölden Saalbach Schladming
Malediven Seychellen Mauritius Bali Phuket Sansibar Karibik Kuba Jamaika Hawaii Florida Kalifornien Kanaren
Zypern Malta Gozo Island Lappland Schottland Irland Cornwall Algarve Lofoten Dubai Rotes Meer Mittelmeer Adria
Schwarzes Meer Atlantik Pazifik Sahara Sinai Tirol Südtirol Engadin Tessin
"""


def _names(*blocks: str) -> frozenset[str]:
    names = set()
    for block in blocks:
        # str.split() would cut at the no-break space that joins »Gran Canaria«
        for word in re.split(r"[ \t\n]+", block.strip()):
            names.add(fold_german(word.replace(" ", " ")))
    return frozenset(names)


WELL_KNOWN = _names(COUNTRIES, STATES, CITIES, REGIONS)


def well_known(text: str) -> bool:
    """The place is one everybody knows (see above): it stays readable."""
    clean = " ".join(text.replace(" ", " ").split()).strip(" ,.;:()\"'„“»«")
    return fold_german(clean) in WELL_KNOWN
