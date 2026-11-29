const origin = "https://api.weather.gov";
const headers = {
  "Accept": "application/geo+json",
  "User-Agent": "WrapeoWeatherDemo/1.0 (https://github.com/funsionx/wrapeo)",
};

async function getJSON(url) {
  const response = await fetch(url, {
    headers,
    redirect: "error",
    signal: AbortSignal.timeout(10_000),
  });
  if (!response.ok) {
    throw new Error(`Weather API returned HTTP ${response.status}`);
  }
  return response.json();
}

export async function run({latitude, longitude, days}) {
  const point = `${latitude.toFixed(4)},${longitude.toFixed(4)}`;
  const {properties: {forecast, timeZone}} = await getJSON(`${origin}/points/${point}`);
  const forecastURL = new URL(forecast);
  if (forecastURL.origin !== origin) {
    throw new Error("The forecast link must remain on api.weather.gov");
  }

  const {properties: {periods}} = await getJSON(forecastURL);
  const daytime = periods.filter(period => period.isDaytime).slice(0, days);
  if (daytime.length !== days || daytime.some(period => period.temperatureUnit !== "F")) {
    throw new Error("Weather API did not return the requested daytime forecast in Fahrenheit");
  }

  return {
    source: "National Weather Service",
    timezone: timeZone,
    forecast: daytime.map(period => ({
      date: period.startTime.slice(0, 10),
      temperature_f: period.temperature,
      precipitation_pct: period.probabilityOfPrecipitation?.value ?? null,
      outlook: period.shortForecast,
    })),
  };
}
